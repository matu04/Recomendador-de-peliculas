//go:build integration

package recommendations

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"backend/internal/likes"
)

// Estos tests atraviesan el flujo completo con infraestructura REAL:
//
//	Enqueue (Redis) → Claim (BLMOVE) → Processor → PostgreSQL → terminal → Ack (LREM)
//
// Solo los proveedores (Groq, TMDB), el limiter y las esperas son simulados.
// Necesitan TEST_DATABASE_URL (PostgreSQL) Y TEST_REDIS_ADDR (Redis); si falta
// alguna se saltan explícitamente.
//
// Aislamiento: cada test usa claves de Redis EXCLUSIVAS (con un UUID en el
// nombre, ver newTestRedisQueue), nunca las de producción. No hay FLUSHDB ni
// borrado de claves ajenas, y si las claves exclusivas ya existen al empezar el
// test falla en vez de limpiarlas. Es seguro apuntar TEST_REDIS_ADDR al Redis
// del docker-compose aun con el worker corriendo: el worker solo lee las
// claves de producción.

func queueLengths(t *testing.T, rdb *redis.Client, keys testQueueKeys) (pending, processing int64) {
	t.Helper()
	ctx := context.Background()
	pending, err := rdb.LLen(ctx, keys.pending).Result()
	if err != nil {
		t.Fatalf("LLEN pending falló: %v", err)
	}
	processing, err = rdb.LLen(ctx, keys.processing).Result()
	if err != nil {
		t.Fatalf("LLEN processing falló: %v", err)
	}
	return pending, processing
}

func requireQueueLengths(t *testing.T, rdb *redis.Client, keys testQueueKeys, wantPending, wantProcessing int64) {
	t.Helper()
	pending, processing := queueLengths(t, rdb, keys)
	if pending != wantPending || processing != wantProcessing {
		t.Fatalf("listas de Redis esperadas pending=%d processing=%d, fueron pending=%d processing=%d",
			wantPending, wantProcessing, pending, processing)
	}
}

// redisRig es un Processor con la RedisQueue real y proveedores simulados.
type redisRig struct {
	p        *Processor
	groq     *fakeSuggester
	resolver *fakeResolver
	likes    *fakeLikes
	log      *eventLog
}

func newRedisRig(repo processorRepository, queue *RedisQueue) *redisRig {
	log := &eventLog{}
	r := &redisRig{
		groq:     &fakeSuggester{log: log, steps: []suggestStep{{suggestion: goodSuggestion}}},
		resolver: &fakeResolver{log: log, steps: []resolveStep{{rec: goodRecommend}}},
		likes:    &fakeLikes{log: log, list: []likes.Like{{TMDBMovieID: 603, Title: "The Matrix"}}},
		log:      log,
	}
	r.p = NewProcessor(ProcessorDeps{
		Preferences: &fakePreferences{}, Genres: &fakeGenres{},
		Watched: &fakeWatched{}, Interests: &fakeInterests{}, Feedback: &fakeFeedback{},
		Repo:      repo,
		Queue:     queue,
		Likes:     r.likes,
		Suggester: r.groq, Resolver: r.resolver, Limiter: &fakeLimiter{log: log},
	})
	r.p.sleep = func(ctx context.Context, d time.Duration) error { return ctx.Err() } // sin esperas reales
	return r
}

// Camino feliz completo: encolar → reservar → procesar → COMPLETED → Ack.
func TestProcessorRedisIntegration_EnqueueClaimProcessAck(t *testing.T) {
	queue, rdb, keys := newTestRedisQueue(t)
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newPendingRequest(t, pool, repo)

	if err := queue.Enqueue(ctx, id); err != nil {
		t.Fatalf("Enqueue falló: %v", err)
	}
	requireQueueLengths(t, rdb, keys, 1, 0)

	rig := newRedisRig(repo, queue)
	if err := rig.p.processOne(ctx); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	requireState(t, repo, id, StatusCompleted, 1)
	if n := countRecommendations(t, pool, id); n != 1 {
		t.Fatalf("debe haber exactamente una recomendación, hay %d", n)
	}
	// El Ack real (LREM) dejó ambas listas vacías.
	requireQueueLengths(t, rdb, keys, 0, 0)
}

// Mientras el trabajo está en curso (incluida la espera de un reintento en
// memoria) el mensaje permanece en `processing` y NO vuelve a `pending`.
func TestProcessorRedisIntegration_MessageStaysInProcessingDuringInMemoryRetry(t *testing.T) {
	queue, rdb, keys := newTestRedisQueue(t)
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newPendingRequest(t, pool, repo)
	if err := queue.Enqueue(ctx, id); err != nil {
		t.Fatalf("Enqueue falló: %v", err)
	}

	rig := newRedisRig(repo, queue)
	rig.groq.steps = []suggestStep{{err: retryableProviderError()}, {suggestion: goodSuggestion}}
	var pendingDuringRetry, processingDuringRetry int64 = -1, -1
	rig.p.sleep = func(ctx context.Context, d time.Duration) error {
		// Esta es la espera del backoff: el estado de Redis "en vivo".
		pendingDuringRetry, processingDuringRetry = queueLengths(t, rdb, keys)
		return ctx.Err()
	}

	if err := rig.p.processOne(ctx); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if pendingDuringRetry != 0 || processingDuringRetry != 1 {
		t.Fatalf("durante el retry el mensaje debe seguir reservado: pending=%d processing=%d", pendingDuringRetry, processingDuringRetry)
	}
	requireState(t, repo, id, StatusCompleted, 2)
	requireQueueLengths(t, rdb, keys, 0, 0) // un único Ack, al final
}

// Shutdown durante el trabajo: sin Ack, el mensaje queda en `processing`; el
// reclaim del arranque (real) lo devuelve a `pending` y un worker nuevo lo
// completa. Es la recuperación de punta a punta.
func TestProcessorRedisIntegration_ShutdownThenReclaimThenComplete(t *testing.T) {
	queue, rdb, keys := newTestRedisQueue(t)
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newPendingRequest(t, pool, repo)
	if err := queue.Enqueue(ctx, id); err != nil {
		t.Fatalf("Enqueue falló: %v", err)
	}

	// Primer worker: recibe SIGTERM durante la llamada a Groq.
	shutdownCtx, cancel := context.WithCancel(ctx)
	first := newRedisRig(repo, queue)
	first.groq.steps = []suggestStep{{hook: cancel, err: context.Canceled}}
	if err := first.p.processOne(shutdownCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}
	requireState(t, repo, id, StatusProcessing, 1)
	requireQueueLengths(t, rdb, keys, 0, 1) // sin Ack: sigue reservado

	// Reinicio: el reclaim del arranque devuelve el mensaje a pending.
	reclaimed, err := queue.ReclaimAbandoned(ctx)
	if err != nil || reclaimed != 1 {
		t.Fatalf("ReclaimAbandoned: esperado 1 recuperado, fue %d (err %v)", reclaimed, err)
	}
	requireQueueLengths(t, rdb, keys, 1, 0)

	// Segundo worker: procesa el mismo mensaje y completa.
	second := newRedisRig(repo, queue)
	if err := second.p.processOne(ctx); err != nil {
		t.Fatalf("error inesperado tras el reinicio: %v", err)
	}
	requireState(t, repo, id, StatusCompleted, 2)
	requireQueueLengths(t, rdb, keys, 0, 0)
}

// flakyCompleteRepo simula un corte de PostgreSQL justo al persistir el
// resultado: Complete falla las primeras `failures` veces.
type flakyCompleteRepo struct {
	*Repository
	failures int
}

func (r *flakyCompleteRepo) Complete(ctx context.Context, id uuid.UUID, rec Recommendation) (bool, error) {
	if r.failures > 0 {
		r.failures--
		return false, errors.New("postgres caído (simulado)")
	}
	return r.Repository.Complete(ctx, id, rec)
}

// Fallo de infraestructura al persistir: el Requeue REAL (LMOVE posicional)
// devuelve el mensaje a `pending` sin Ack; el siguiente ciclo lo re-reclama y
// completa. La llamada a Groq se repite y attempts suma (costo aceptado).
func TestProcessorRedisIntegration_InfraFailure_RequeuesAndRecovers(t *testing.T) {
	queue, rdb, keys := newTestRedisQueue(t)
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newPendingRequest(t, pool, repo)
	if err := queue.Enqueue(ctx, id); err != nil {
		t.Fatalf("Enqueue falló: %v", err)
	}

	rig := newRedisRig(&flakyCompleteRepo{Repository: repo, failures: 1}, queue)

	if err := rig.p.processOne(ctx); err == nil {
		t.Fatal("se esperaba el error de infraestructura de Complete")
	}
	requireState(t, repo, id, StatusProcessing, 1)
	requireQueueLengths(t, rdb, keys, 1, 0) // Requeue real: de vuelta en pending, sin Ack
	if n := countRecommendations(t, pool, id); n != 0 {
		t.Fatalf("no debe haberse persistido nada, hay %d recomendaciones", n)
	}

	if err := rig.p.processOne(ctx); err != nil {
		t.Fatalf("error inesperado en el segundo ciclo: %v", err)
	}
	requireState(t, repo, id, StatusCompleted, 2)
	if rig.groq.calls != 2 {
		t.Fatalf("la llamada a Groq se repite tras el fallo de infraestructura: %d llamadas", rig.groq.calls)
	}
	requireQueueLengths(t, rdb, keys, 0, 0)
}

// Un mensaje duplicado sobre una request ya COMPLETED se ackea (LREM real) sin
// llamar a proveedores.
func TestProcessorRedisIntegration_DuplicateOnCompleted_AcksWithoutProviders(t *testing.T) {
	queue, rdb, keys := newTestRedisQueue(t)
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newPendingRequest(t, pool, repo)

	rig := newRedisRig(repo, queue)
	for i := 0; i < 2; i++ { // el mismo request_id encolado dos veces
		if err := queue.Enqueue(ctx, id); err != nil {
			t.Fatalf("Enqueue falló: %v", err)
		}
	}
	requireQueueLengths(t, rdb, keys, 2, 0)

	if err := rig.p.processOne(ctx); err != nil { // el original: COMPLETED
		t.Fatalf("error inesperado: %v", err)
	}
	if err := rig.p.processOne(ctx); err != nil { // el duplicado: ack sin proveedores
		t.Fatalf("error inesperado con el duplicado: %v", err)
	}

	requireState(t, repo, id, StatusCompleted, 1)
	if rig.groq.calls != 1 || rig.resolver.calls != 1 {
		t.Fatalf("el duplicado no debe llamar a proveedores: groq=%d resolve=%d", rig.groq.calls, rig.resolver.calls)
	}
	requireQueueLengths(t, rdb, keys, 0, 0)
}

// Mensajes inválidos (corruptos) en la cola con Redis real. Según el contrato
// actual de Claim: el mensaje se mueve a `processing`, no se puede parsear, se
// remueve de `processing` con LREM y Claim devuelve un error (ErrQueue).
// Demostramos que:
//   - el mensaje inválido no se procesa como una request (no llega a likes,
//     Groq ni TMDB, y no toca PostgreSQL);
//   - Redis queda coherente (nada varado en `processing`, no reaparece en
//     `pending`);
//   - un mensaje VÁLIDO encolado detrás sobrevive y se procesa normalmente;
//   - una clave ajena (creada por el test) no se toca.
func TestProcessorRedisIntegration_InvalidMessage_IsDiscardedAndNeverReachesProviders(t *testing.T) {
	queue, rdb, keys := newTestRedisQueue(t)
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	// Una clave "ajena" con un mensaje válido, para comprobar que no se toca.
	foreignKey := keys.prefix + ":foreign"
	foreignMessage := uuid.NewString()
	if err := rdb.RPush(ctx, foreignKey, foreignMessage).Err(); err != nil {
		t.Fatalf("no se pudo preparar la clave ajena: %v", err)
	}
	t.Cleanup(func() { rdb.Del(context.Background(), foreignKey) }) // solo lo creado por este test

	validID, _ := newPendingRequest(t, pool, repo)
	garbage := []string{"esto-no-es-un-uuid", "", `{"request_id":"no-es-un-uuid"}`}
	for _, g := range garbage {
		if err := rdb.RPush(ctx, keys.pending, g).Err(); err != nil {
			t.Fatalf("no se pudo encolar el mensaje corrupto %q: %v", g, err)
		}
	}
	if err := queue.Enqueue(ctx, validID); err != nil { // el válido, detrás de la basura
		t.Fatalf("Enqueue falló: %v", err)
	}
	requireQueueLengths(t, rdb, keys, int64(len(garbage))+1, 0)

	rig := newRedisRig(repo, queue)

	for i, g := range garbage {
		err := rig.p.processOne(ctx)
		if !errors.Is(err, ErrQueue) {
			t.Fatalf("mensaje corrupto %q: se esperaba ErrQueue, fue %v", g, err)
		}
		// Nada varado en processing y el corrupto no reaparece: queda lo que falta.
		remaining := int64(len(garbage)-1-i) + 1 // basura restante + el mensaje válido
		requireQueueLengths(t, rdb, keys, remaining, 0)
	}

	// Los mensajes corruptos nunca llegaron a ningún proveedor ni a la base.
	if rig.likes.log.count("likes") != 0 || rig.groq.calls != 0 || rig.resolver.calls != 0 {
		t.Fatalf("un mensaje corrupto no debe llegar a likes/Groq/TMDB: eventos %q", rig.log.events)
	}
	requireState(t, repo, validID, StatusPending, 0) // la request válida sigue intacta

	// El mensaje válido detrás de la basura se procesa con normalidad.
	if err := rig.p.processOne(ctx); err != nil {
		t.Fatalf("error inesperado con el mensaje válido: %v", err)
	}
	requireState(t, repo, validID, StatusCompleted, 1)
	requireQueueLengths(t, rdb, keys, 0, 0)

	// La clave ajena quedó exactamente como estaba.
	got, err := rdb.LRange(ctx, foreignKey, 0, -1).Result()
	if err != nil || !slices.Equal(got, []string{foreignMessage}) {
		t.Fatalf("la clave ajena no debe modificarse: %v (err %v)", got, err)
	}
}
