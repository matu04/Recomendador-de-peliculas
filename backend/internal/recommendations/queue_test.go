//go:build integration

package recommendations

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// testQueueKeys son las claves EXCLUSIVAS de un test.
type testQueueKeys struct {
	prefix     string
	pending    string
	processing string
}

// newTestRedisQueue devuelve una RedisQueue real que trabaja con claves únicas
// por test (prefijo con un UUID), nunca con las de producción. Reglas:
//   - no vacía ni reutiliza claves ajenas: no hay FLUSHDB ni DEL de las claves
//     de producción (recommendations:pending / recommendations:processing);
//   - si las claves exclusivas ya tienen datos al empezar, el test FALLA en
//     lugar de limpiarlos (no serían propios);
//   - el cleanup borra únicamente esas dos claves.
//
// Se salta explícitamente si TEST_REDIS_ADDR no está definida.
func newTestRedisQueue(t *testing.T) (*RedisQueue, *redis.Client, testQueueKeys) {
	t.Helper()

	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR no está seteada, se salta el test de integración")
	}

	client := redis.NewClient(&redis.Options{Addr: addr})
	prefix := "test:recommendations:" + uuid.NewString()
	keys := testQueueKeys{prefix: prefix, pending: prefix + ":pending", processing: prefix + ":processing"}
	t.Cleanup(func() {
		client.Del(context.Background(), keys.pending, keys.processing) // solo las claves de este test
		client.Close()
	})

	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("no se pudo conectar a Redis de test: %v", err)
	}
	// Las claves llevan un UUID nuevo: si ya existen, algo ajeno las está
	// usando. No se limpian; se falla.
	if n, err := client.Exists(ctx, keys.pending, keys.processing).Result(); err != nil || n != 0 {
		t.Fatalf("las claves exclusivas del test ya existen (n=%d, err=%v): no se borran datos ajenos", n, err)
	}
	return newRedisQueueWithKeys(client, keys.pending, keys.processing), client, keys
}

func TestRedisQueue_EnqueueClaimAck_Roundtrip(t *testing.T) {
	q, client, keys := newTestRedisQueue(t)
	ctx := context.Background()

	id := uuid.New()
	if err := q.Enqueue(ctx, id); err != nil {
		t.Fatalf("Enqueue falló: %v", err)
	}

	claimed, ok, err := q.Claim(ctx, 2*time.Second)
	if err != nil {
		t.Fatalf("Claim falló: %v", err)
	}
	if !ok || claimed != id {
		t.Fatalf("se esperaba claim exitoso de %v, fue ok=%v id=%v", id, ok, claimed)
	}

	// Debe estar en processing, no en pending.
	pendingLen, _ := client.LLen(ctx, keys.pending).Result()
	processingLen, _ := client.LLen(ctx, keys.processing).Result()
	if pendingLen != 0 || processingLen != 1 {
		t.Fatalf("se esperaba pending=0 processing=1, fue pending=%d processing=%d", pendingLen, processingLen)
	}

	if err := q.Ack(ctx, id); err != nil {
		t.Fatalf("Ack falló: %v", err)
	}
	processingLen, _ = client.LLen(ctx, keys.processing).Result()
	if processingLen != 0 {
		t.Fatalf("se esperaba processing=0 tras Ack, fue %d", processingLen)
	}
}

func TestRedisQueue_Claim_EmptyQueue_TimesOutWithoutError(t *testing.T) {
	q, _, _ := newTestRedisQueue(t)

	_, ok, err := q.Claim(context.Background(), 300*time.Millisecond)
	if err != nil {
		t.Fatalf("un timeout no debería ser un error: %v", err)
	}
	if ok {
		t.Fatal("se esperaba ok=false cuando no hay nada para reclamar")
	}
}

func TestRedisQueue_Claim_MalformedMessage_ReturnsError(t *testing.T) {
	q, client, keys := newTestRedisQueue(t)
	ctx := context.Background()

	if err := client.RPush(ctx, keys.pending, "esto-no-es-un-uuid").Err(); err != nil {
		t.Fatalf("no se pudo preparar el mensaje corrupto: %v", err)
	}

	_, _, err := q.Claim(ctx, 2*time.Second)
	if err == nil {
		t.Fatal("se esperaba un error por mensaje malformado")
	}

	// El mensaje malformado no debe quedar varado en processing: BLMOVE ya
	// lo movió ahí antes de que se pudiera parsear, y Claim debe limpiarlo
	// para no atascarlo indefinidamente (se re-descubriría en cada
	// reinicio del worker vía ReclaimAbandoned sin resolverse jamás).
	processingLen, err := client.LLen(ctx, keys.processing).Result()
	if err != nil {
		t.Fatalf("no se pudo consultar processing: %v", err)
	}
	if processingLen != 0 {
		t.Fatalf("el mensaje malformado quedó varado en processing (len=%d), debería haberse limpiado", processingLen)
	}

	pendingLen, err := client.LLen(ctx, keys.pending).Result()
	if err != nil {
		t.Fatalf("no se pudo consultar pending: %v", err)
	}
	if pendingLen != 0 {
		t.Fatalf("el mensaje malformado no debe reaparecer en pending, fue len=%d", pendingLen)
	}
}

func TestRedisQueue_Requeue_MovesFromProcessingToPending(t *testing.T) {
	q, client, keys := newTestRedisQueue(t)
	ctx := context.Background()

	id := uuid.New()
	if err := q.Enqueue(ctx, id); err != nil {
		t.Fatalf("Enqueue falló: %v", err)
	}
	if _, ok, err := q.Claim(ctx, 2*time.Second); err != nil || !ok {
		t.Fatalf("Claim falló: ok=%v err=%v", ok, err)
	}

	if err := q.Requeue(ctx, id); err != nil {
		t.Fatalf("Requeue falló: %v", err)
	}

	pendingLen, _ := client.LLen(ctx, keys.pending).Result()
	processingLen, _ := client.LLen(ctx, keys.processing).Result()
	if pendingLen != 1 || processingLen != 0 {
		t.Fatalf("se esperaba pending=1 processing=0 tras Requeue, fue pending=%d processing=%d", pendingLen, processingLen)
	}

	// El item reencolado debe poder reclamarse de nuevo.
	claimed, ok, err := q.Claim(ctx, 2*time.Second)
	if err != nil || !ok || claimed != id {
		t.Fatalf("se esperaba poder reclamar el item reencolado: ok=%v id=%v err=%v", ok, claimed, err)
	}
}

func TestRedisQueue_ReclaimAbandoned_MovesEverythingBackToPending(t *testing.T) {
	q, client, keys := newTestRedisQueue(t)
	ctx := context.Background()

	// Simula lo que queda en "processing" tras un crash: items empujados
	// ahí directamente, sin pasar por Claim (como si un worker anterior
	// los hubiera reclamado y luego muerto antes de hacer Ack).
	abandoned1, abandoned2 := uuid.New(), uuid.New()
	if err := client.RPush(ctx, keys.processing, abandoned1.String(), abandoned2.String()).Err(); err != nil {
		t.Fatalf("no se pudo preparar el estado de processing: %v", err)
	}

	count, err := q.ReclaimAbandoned(ctx)
	if err != nil {
		t.Fatalf("ReclaimAbandoned falló: %v", err)
	}
	if count != 2 {
		t.Fatalf("se esperaban 2 elementos recuperados, fueron %d", count)
	}

	processingLen, _ := client.LLen(ctx, keys.processing).Result()
	pendingLen, _ := client.LLen(ctx, keys.pending).Result()
	if processingLen != 0 || pendingLen != 2 {
		t.Fatalf("se esperaba processing=0 pending=2, fue processing=%d pending=%d", processingLen, pendingLen)
	}
}

func TestRedisQueue_ReclaimAbandoned_EmptyProcessing_NoOp(t *testing.T) {
	q, _, _ := newTestRedisQueue(t)

	count, err := q.ReclaimAbandoned(context.Background())
	if err != nil {
		t.Fatalf("ReclaimAbandoned no debería fallar con processing vacío: %v", err)
	}
	if count != 0 {
		t.Fatalf("se esperaban 0 elementos recuperados, fueron %d", count)
	}
}
