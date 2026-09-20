//go:build integration

package recommendations

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/likes"
)

// integrationRig arma un Processor real sobre el Repository real (PostgreSQL)
// con la cola y los proveedores simulados. Sirve para verificar la máquina de
// estados con la semántica SQL de verdad, incluido el reinicio del worker: un
// "reinicio" es construir otro Processor sobre la misma base.
type integrationRig struct {
	repo     *Repository
	queue    *fakeProcessorQueue
	groq     *fakeSuggester
	resolver *fakeResolver
	sleeps   []time.Duration
	p        *Processor
}

func newIntegrationRig(t *testing.T, repo *Repository, requestID uuid.UUID) *integrationRig {
	t.Helper()
	log := &eventLog{}
	r := &integrationRig{
		repo:     repo,
		queue:    &fakeProcessorQueue{log: log, claimID: requestID, claimOK: true},
		groq:     &fakeSuggester{log: log, steps: []suggestStep{{suggestion: goodSuggestion}}},
		resolver: &fakeResolver{log: log, steps: []resolveStep{{rec: goodRecommend}}},
	}
	r.p = NewProcessor(ProcessorDeps{
		Preferences: &fakePreferences{}, Genres: &fakeGenres{},
		Watched: &fakeWatched{}, Interests: &fakeInterests{}, Feedback: repo,
		Repo:      repo,
		Queue:     r.queue,
		Likes:     &fakeLikes{log: log, list: []likes.Like{{TMDBMovieID: 603, Title: "The Matrix"}}},
		Suggester: r.groq, Resolver: r.resolver, Limiter: &fakeLimiter{log: log},
	})
	r.p.sleep = func(ctx context.Context, d time.Duration) error {
		r.sleeps = append(r.sleeps, d)
		return ctx.Err()
	}
	return r
}

func (r *integrationRig) restart(t *testing.T, requestID uuid.UUID) *integrationRig {
	t.Helper()
	return newIntegrationRig(t, r.repo, requestID)
}

func requireState(t *testing.T, repo *Repository, id uuid.UUID, wantStatus Status, wantAttempts int) Request {
	t.Helper()
	got := getRequest(t, repo, id)
	if got.Status != wantStatus || got.Attempts != wantAttempts {
		t.Fatalf("esperado %v con attempts=%d, fue %v con attempts=%d", wantStatus, wantAttempts, got.Status, got.Attempts)
	}
	return got
}

func TestProcessorIntegration_Success_PersistsRecommendationAndCompletes(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	rig := newIntegrationRig(t, repo, id)

	if err := rig.p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	got := requireState(t, repo, id, StatusCompleted, 1)
	if got.LastError != nil {
		t.Fatalf("COMPLETED debe dejar last_error en NULL, fue %q", *got.LastError)
	}
	stored := readRecommendation(t, pool, id)
	if stored.TMDBMovieID != goodRecommend.TMDBMovieID || stored.Title != goodRecommend.Title || stored.Reasoning != goodRecommend.Reasoning {
		t.Fatalf("recomendación persistida inesperada: %+v", stored)
	}
	if rig.queue.log.count("queue.ack") != 1 {
		t.Fatalf("esperado un Ack tras el estado terminal: %q", rig.queue.log.events)
	}
}

func TestProcessorIntegration_RetryThenSuccess_CountsAttemptsAndClearsLastError(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	rig := newIntegrationRig(t, repo, id)
	rig.groq.steps = []suggestStep{{err: retryableProviderError()}, {suggestion: goodSuggestion}}

	if err := rig.p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	got := requireState(t, repo, id, StatusCompleted, 2)
	if got.LastError != nil {
		t.Fatalf("el last_error del intento fallido debe limpiarse al completar, fue %q", *got.LastError)
	}
	if n := countRecommendations(t, pool, id); n != 1 {
		t.Fatalf("debe haber exactamente una recomendación, hay %d", n)
	}
}

// Con maxAttempts=4: cuatro intentos reales, después FAILED, sin quinto Groq.
func TestProcessorIntegration_AttemptLimit_FourAttemptsThenFailed(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	rig := newIntegrationRig(t, repo, id)
	rig.resolver.steps = []resolveStep{{err: ErrAlreadyLiked}}

	if err := rig.p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	got := requireState(t, repo, id, StatusFailed, 4)
	if got.LastError == nil || *got.LastError != msgExhausted {
		t.Fatalf("last_error esperado %q, fue %v", msgExhausted, got.LastError)
	}
	if rig.groq.calls != 4 {
		t.Fatalf("exactamente 4 llamadas a Groq, hubo %d", rig.groq.calls)
	}
	if n := countRecommendations(t, pool, id); n != 0 {
		t.Fatalf("una request FAILED no tiene recomendación, hay %d", n)
	}
}

func TestProcessorIntegration_NoLikes_FailsWithGenericMessage(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	rig := newIntegrationRig(t, repo, id)
	rig.p.likes = &fakeLikes{log: rig.queue.log}

	if err := rig.p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	got := requireState(t, repo, id, StatusFailed, 1)
	if got.LastError == nil || *got.LastError != msgNoLikes {
		t.Fatalf("last_error esperado %q, fue %v", msgNoLikes, got.LastError)
	}
	if rig.groq.calls != 0 || rig.resolver.calls != 0 {
		t.Fatal("sin likes no debe llamarse a Groq ni a TMDB")
	}
}

// Shutdown durante el backoff: queda RETRYING (sin Ack); al reiniciar, el
// worker lo retoma (RETRYING -> PROCESSING) y lo completa.
func TestProcessorIntegration_ShutdownDuringBackoff_RestartCompletes(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	rig := newIntegrationRig(t, repo, id)
	rig.groq.steps = []suggestStep{{err: retryableProviderError()}}

	ctx, cancel := context.WithCancel(context.Background())
	rig.p.sleep = func(ctx context.Context, d time.Duration) error {
		cancel() // SIGTERM durante la espera
		return ctx.Err()
	}
	if err := rig.p.processOne(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}

	got := requireState(t, repo, id, StatusRetrying, 1)
	if got.LastError == nil || *got.LastError != msgRetrying {
		t.Fatalf("last_error esperado %q, fue %v", msgRetrying, got.LastError)
	}
	if rig.queue.log.count("queue.ack") != 0 {
		t.Fatal("el shutdown no debe hacer Ack")
	}

	// Reinicio del worker: el mismo mensaje (recuperado por ReclaimAbandoned) se procesa de nuevo.
	restarted := rig.restart(t, id)
	if err := restarted.p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado tras el reinicio: %v", err)
	}
	requireState(t, repo, id, StatusCompleted, 2)
	if n := countRecommendations(t, pool, id); n != 1 {
		t.Fatalf("debe haber exactamente una recomendación, hay %d", n)
	}
}

// Shutdown durante la llamada a Groq: queda PROCESSING (sin FAILED ni Ack); al
// reiniciar se recupera desde PROCESSING (contrato de ClaimForProcessing).
func TestProcessorIntegration_ShutdownDuringGroq_RestartRecoversProcessing(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	rig := newIntegrationRig(t, repo, id)

	ctx, cancel := context.WithCancel(context.Background())
	rig.groq.steps = []suggestStep{{hook: cancel, err: context.Canceled}}
	if err := rig.p.processOne(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}

	got := requireState(t, repo, id, StatusProcessing, 1)
	if got.LastError != nil {
		t.Fatalf("el shutdown no debe escribir last_error, fue %q", *got.LastError)
	}
	if rig.queue.log.count("queue.ack") != 0 {
		t.Fatal("el shutdown no debe hacer Ack")
	}

	restarted := rig.restart(t, id)
	if err := restarted.p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado tras el reinicio: %v", err)
	}
	requireState(t, repo, id, StatusCompleted, 2)
}

// Un crash durante el último intento deja PROCESSING con attempts=max: al
// recuperarlo el claim (atómico) la cierra como FAILED SIN incrementar attempts,
// y el Processor solo ackea. Cero proveedores. attempts == max, nunca max+1.
func TestProcessorIntegration_RecoveryWithAttemptsExhausted_FailsWithoutProvidersAndWithoutMaxPlusOne(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	ctx := context.Background()
	for i := 0; i < DefaultMaxAttempts; i++ { // cuatro intentos que terminaron en crash
		if _, ok, err := repo.ClaimForProcessing(ctx, id, DefaultMaxAttempts, msgExhausted); err != nil || !ok {
			t.Fatalf("claim #%d falló: ok=%v err=%v", i+1, ok, err)
		}
	}
	rig := newIntegrationRig(t, repo, id)

	if err := rig.p.processOne(ctx); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	got := requireState(t, repo, id, StatusFailed, DefaultMaxAttempts)
	if got.LastError == nil || *got.LastError != msgExhausted {
		t.Fatalf("last_error esperado %q, fue %v", msgExhausted, got.LastError)
	}
	if rig.groq.calls != 0 || rig.resolver.calls != 0 || rig.queue.log.count("likes") != 0 {
		t.Fatal("con los intentos agotados no debe llamarse a ningún proveedor")
	}
	if rig.queue.log.count("queue.ack") != 1 {
		t.Fatal("el FAILED quedó persistido por el claim: debe hacerse Ack")
	}
}

// Un SIGTERM durante el cuarto (último) intento cuenta como intento: al
// reiniciar, la request se cierra como FAILED con attempts=4, sin ninguna
// llamada adicional a Groq.
func TestProcessorIntegration_ShutdownDuringLastAttempt_RestartFailsWithoutExtraGroqCall(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	rig := newIntegrationRig(t, repo, id)
	rig.resolver.steps = []resolveStep{{err: ErrAlreadyLiked}}

	ctx, cancel := context.WithCancel(context.Background())
	// Los intentos 1 a 3 fallan; en el 4.º llega el shutdown durante Groq.
	rig.groq.steps = []suggestStep{
		{suggestion: goodSuggestion}, {suggestion: goodSuggestion}, {suggestion: goodSuggestion},
		{hook: cancel, err: context.Canceled},
	}
	if err := rig.p.processOne(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}
	requireState(t, repo, id, StatusProcessing, DefaultMaxAttempts)
	if rig.groq.calls != 4 {
		t.Fatalf("hasta el shutdown hubo 4 llamadas a Groq, fueron %d", rig.groq.calls)
	}

	restarted := rig.restart(t, id)
	if err := restarted.p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado tras el reinicio: %v", err)
	}
	requireState(t, repo, id, StatusFailed, DefaultMaxAttempts) // nunca 5
	if restarted.groq.calls != 0 || restarted.resolver.calls != 0 {
		t.Fatal("tras el reinicio no debe haber ninguna llamada a proveedores")
	}
}

// maxAttempts reducido por configuración respecto de una request existente
// (RETRYING con 3 intentos y un máximo nuevo de 2): se cierra como FAILED sin
// tocar attempts y sin proveedores.
func TestProcessorIntegration_ReducedMaxAttempts_ClosesExistingRetryingRequest(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, ok, err := repo.ClaimForProcessing(ctx, id, DefaultMaxAttempts, msgExhausted); err != nil || !ok {
			t.Fatalf("claim #%d falló: ok=%v err=%v", i+1, ok, err)
		}
	}
	if ok, err := repo.MarkRetrying(ctx, id, msgRetrying); err != nil || !ok {
		t.Fatalf("MarkRetrying falló: ok=%v err=%v", ok, err)
	}
	rig := newIntegrationRig(t, repo, id)
	rig.p.maxAttempts = 2

	if err := rig.p.processOne(ctx); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	got := requireState(t, repo, id, StatusFailed, 3)
	if got.LastError == nil || *got.LastError != msgExhausted {
		t.Fatalf("last_error esperado %q, fue %v", msgExhausted, got.LastError)
	}
	if rig.groq.calls != 0 || rig.resolver.calls != 0 {
		t.Fatal("no debe llamarse a ningún proveedor")
	}
	if rig.queue.log.count("queue.ack") != 1 {
		t.Fatal("el FAILED quedó persistido: debe hacerse Ack")
	}
}

// Un mensaje duplicado sobre una request ya COMPLETED se ackea sin llamar a
// proveedores ni duplicar la recomendación.
func TestProcessorIntegration_DuplicateMessageOnCompleted_AcksWithoutProviders(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)
	rig := newIntegrationRig(t, repo, id)

	if err := rig.p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	duplicate := rig.restart(t, id)
	if err := duplicate.p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado con el duplicado: %v", err)
	}

	requireState(t, repo, id, StatusCompleted, 1)
	if duplicate.groq.calls != 0 || duplicate.resolver.calls != 0 {
		t.Fatal("un duplicado sobre una request terminal no debe llamar a proveedores")
	}
	if duplicate.queue.log.count("queue.ack") != 1 {
		t.Fatal("el duplicado debe ackearse")
	}
	if n := countRecommendations(t, pool, id); n != 1 {
		t.Fatalf("no debe duplicarse la recomendación, hay %d", n)
	}
}
