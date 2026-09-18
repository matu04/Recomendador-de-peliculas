package recommendations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	pendingKey    = "recommendations:pending"
	processingKey = "recommendations:processing"
)

// ErrQueue envuelve cualquier fallo de infraestructura de Redis (red,
// timeout, respuesta inesperada). Nunca se expone el detalle interno al
// cliente HTTP; solo se loguea.
var ErrQueue = errors.New("error en la cola de recomendaciones")

type RedisQueue struct {
	client        *redis.Client
	pendingKey    string
	processingKey string
}

// NewRedisQueue usa las claves de producción (pendingKey y processingKey).
func NewRedisQueue(client *redis.Client) *RedisQueue {
	return newRedisQueueWithKeys(client, pendingKey, processingKey)
}

// newRedisQueueWithKeys permite usar otras claves. Solo lo usan los tests de
// integración, que trabajan con claves exclusivas por test para no tocar nunca
// las de un worker real.
func newRedisQueueWithKeys(client *redis.Client, pending, processing string) *RedisQueue {
	return &RedisQueue{client: client, pendingKey: pending, processingKey: processing}
}

// Enqueue agrega un request_id al final de la lista de pendientes.
func (q *RedisQueue) Enqueue(ctx context.Context, requestID uuid.UUID) error {
	if err := q.client.RPush(ctx, q.pendingKey, requestID.String()).Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrQueue, err)
	}
	return nil
}

// Claim mueve atómicamente el primer elemento de pending a processing y lo
// devuelve. El elemento queda reservado en processing hasta que se llame a
// Ack o hasta que ReclaimAbandoned lo recupere en un próximo arranque.
// ok=false (sin error) significa que no había nada para reclamar dentro
// del timeout dado.
func (q *RedisQueue) Claim(ctx context.Context, timeout time.Duration) (requestID uuid.UUID, ok bool, err error) {
	val, err := q.client.BLMove(ctx, q.pendingKey, q.processingKey, "LEFT", "RIGHT", timeout).Result()
	if errors.Is(err, redis.Nil) {
		return uuid.UUID{}, false, nil
	}
	if err != nil {
		return uuid.UUID{}, false, fmt.Errorf("%w: %v", ErrQueue, err)
	}

	id, parseErr := uuid.Parse(val)
	if parseErr != nil {
		// BLMOVE ya movió val a processing antes de que supiéramos que era
		// inválido: si no lo limpiamos acá, queda varado ahí para siempre
		// (ReclaimAbandoned solo lo devuelve a pending en cada reinicio,
		// donde se vuelve a intentar parsear y se vuelve a atascar).
		if remErr := q.client.LRem(ctx, q.processingKey, 1, val).Err(); remErr != nil {
			return uuid.UUID{}, false, fmt.Errorf(
				"%w: mensaje inválido en la cola (%v); además no se pudo remover de processing: %v",
				ErrQueue, parseErr, remErr,
			)
		}
		return uuid.UUID{}, false, fmt.Errorf("%w: mensaje inválido en la cola, descartado: %v", ErrQueue, parseErr)
	}
	return id, true, nil
}

// Ack quita el elemento de processing tras un resultado definitivo
// (procesado con éxito, o ya no corresponde procesarlo). Es distinto de
// Requeue: Ack asume que ya no hace falta reintentar este ciclo.
func (q *RedisQueue) Ack(ctx context.Context, requestID uuid.UUID) error {
	if err := q.client.LRem(ctx, q.processingKey, 1, requestID.String()).Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrQueue, err)
	}
	return nil
}

// Requeue devuelve un elemento de processing a pending. Se usa cuando
// ClaimForProcessing falló por un error real de infraestructura (no un
// "ya estaba tomado"): el mensaje ya fue reclamado atómicamente por
// BLMOVE y no se puede perder, pero tampoco corresponde dejarlo varado en
// processing hasta un reinicio si el propio worker sigue vivo.
//
// IMPORTANTE: esta implementación mueve por posición (el extremo derecho
// de processing, "RIGHT"), no por valor — requestID no se usa para
// filtrar cuál elemento mover. Es un LMOVE atómico deliberado: Redis no
// ofrece una forma atómica de "mover el elemento que coincide con este
// valor", y agregar un LREM+LPUSH no atómico introduciría una ventana de
// pérdida real que hoy no existe.
//
// Esto es correcto ÚNICAMENTE bajo las invariantes actuales:
//   - corre un solo worker;
//   - processOne es estrictamente secuencial (nunca hay dos Claim en
//     vuelo a la vez);
//   - por lo tanto, el único item que puede haber en el extremo derecho
//     de processing en este punto es el que este mismo ciclo acaba de
//     reclamar con Claim (es el único lugar que empuja a ese extremo).
//
// Si en el futuro se soporta más de un worker o procesamiento
// concurrente dentro de un mismo worker, esta suposición deja de
// sostenerse y esta función debe revisarse (por ejemplo, requiriendo un
// mecanismo que identifique el elemento por valor, no por posición).
func (q *RedisQueue) Requeue(ctx context.Context, requestID uuid.UUID) error {
	if err := q.client.LMove(ctx, q.processingKey, q.pendingKey, "RIGHT", "LEFT").Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrQueue, err)
	}
	return nil
}

// ReclaimAbandoned mueve todo lo que haya quedado en processing de vuelta
// a pending. Se llama una sola vez, al arrancar el worker.
//
// Es válida ÚNICAMENTE porque corre un solo worker (ver CLAUDE.md /
// decisión aprobada): si al arrancar hay algo en processing, solo puede
// ser un resto de una corrida anterior de este mismo proceso que murió a
// mitad de camino, nunca de otro worker todavía en ejecución. Si en el
// futuro se ejecuta más de un worker, este mecanismo deja de ser correcto
// y debe reemplazarse por uno que distinga "en proceso activamente" de
// "abandonado" (por ejemplo, Redis Streams con XPENDING/XCLAIM, o un
// timestamp de claim con visibility timeout).
func (q *RedisQueue) ReclaimAbandoned(ctx context.Context) (int, error) {
	count := 0
	for {
		err := q.client.LMove(ctx, q.processingKey, q.pendingKey, "LEFT", "RIGHT").Err()
		if errors.Is(err, redis.Nil) {
			return count, nil
		}
		if err != nil {
			return count, fmt.Errorf("%w: %v", ErrQueue, err)
		}
		count++
	}
}
