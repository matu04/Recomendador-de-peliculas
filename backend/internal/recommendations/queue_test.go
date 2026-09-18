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

func newTestRedisClient(t *testing.T) *redis.Client {
	t.Helper()

	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR no está seteada, se salta el test de integración")
	}

	client := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() {
		client.Del(context.Background(), pendingKey, processingKey)
		client.Close()
	})

	if err := client.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("no se pudo conectar a Redis de test: %v", err)
	}
	// Empezar cada test con las listas vacías, sin asumir estado previo.
	client.Del(context.Background(), pendingKey, processingKey)
	return client
}

func TestRedisQueue_EnqueueClaimAck_Roundtrip(t *testing.T) {
	client := newTestRedisClient(t)
	q := NewRedisQueue(client)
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
	pendingLen, _ := client.LLen(ctx, pendingKey).Result()
	processingLen, _ := client.LLen(ctx, processingKey).Result()
	if pendingLen != 0 || processingLen != 1 {
		t.Fatalf("se esperaba pending=0 processing=1, fue pending=%d processing=%d", pendingLen, processingLen)
	}

	if err := q.Ack(ctx, id); err != nil {
		t.Fatalf("Ack falló: %v", err)
	}
	processingLen, _ = client.LLen(ctx, processingKey).Result()
	if processingLen != 0 {
		t.Fatalf("se esperaba processing=0 tras Ack, fue %d", processingLen)
	}
}

func TestRedisQueue_Claim_EmptyQueue_TimesOutWithoutError(t *testing.T) {
	client := newTestRedisClient(t)
	q := NewRedisQueue(client)

	_, ok, err := q.Claim(context.Background(), 300*time.Millisecond)
	if err != nil {
		t.Fatalf("un timeout no debería ser un error: %v", err)
	}
	if ok {
		t.Fatal("se esperaba ok=false cuando no hay nada para reclamar")
	}
}

func TestRedisQueue_Claim_MalformedMessage_ReturnsError(t *testing.T) {
	client := newTestRedisClient(t)
	q := NewRedisQueue(client)
	ctx := context.Background()

	if err := client.RPush(ctx, pendingKey, "esto-no-es-un-uuid").Err(); err != nil {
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
	processingLen, err := client.LLen(ctx, processingKey).Result()
	if err != nil {
		t.Fatalf("no se pudo consultar processing: %v", err)
	}
	if processingLen != 0 {
		t.Fatalf("el mensaje malformado quedó varado en processing (len=%d), debería haberse limpiado", processingLen)
	}

	pendingLen, err := client.LLen(ctx, pendingKey).Result()
	if err != nil {
		t.Fatalf("no se pudo consultar pending: %v", err)
	}
	if pendingLen != 0 {
		t.Fatalf("el mensaje malformado no debe reaparecer en pending, fue len=%d", pendingLen)
	}
}

func TestRedisQueue_Requeue_MovesFromProcessingToPending(t *testing.T) {
	client := newTestRedisClient(t)
	q := NewRedisQueue(client)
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

	pendingLen, _ := client.LLen(ctx, pendingKey).Result()
	processingLen, _ := client.LLen(ctx, processingKey).Result()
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
	client := newTestRedisClient(t)
	q := NewRedisQueue(client)
	ctx := context.Background()

	// Simula lo que queda en "processing" tras un crash: items empujados
	// ahí directamente, sin pasar por Claim (como si un worker anterior
	// los hubiera reclamado y luego muerto antes de hacer Ack).
	abandoned1, abandoned2 := uuid.New(), uuid.New()
	if err := client.RPush(ctx, processingKey, abandoned1.String(), abandoned2.String()).Err(); err != nil {
		t.Fatalf("no se pudo preparar el estado de processing: %v", err)
	}

	count, err := q.ReclaimAbandoned(ctx)
	if err != nil {
		t.Fatalf("ReclaimAbandoned falló: %v", err)
	}
	if count != 2 {
		t.Fatalf("se esperaban 2 elementos recuperados, fueron %d", count)
	}

	processingLen, _ := client.LLen(ctx, processingKey).Result()
	pendingLen, _ := client.LLen(ctx, pendingKey).Result()
	if processingLen != 0 || pendingLen != 2 {
		t.Fatalf("se esperaba processing=0 pending=2, fue processing=%d pending=%d", processingLen, pendingLen)
	}
}

func TestRedisQueue_ReclaimAbandoned_EmptyProcessing_NoOp(t *testing.T) {
	client := newTestRedisClient(t)
	q := NewRedisQueue(client)

	count, err := q.ReclaimAbandoned(context.Background())
	if err != nil {
		t.Fatalf("ReclaimAbandoned no debería fallar con processing vacío: %v", err)
	}
	if count != 0 {
		t.Fatalf("se esperaban 0 elementos recuperados, fueron %d", count)
	}
}
