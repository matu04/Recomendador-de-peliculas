package recommendations

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"
)

// claimTimeout es cuánto bloquea cada ciclo esperando un trabajo antes de
// volver a chequear si el contexto se canceló. La cancelación del
// contexto no interrumpe un BLMOVE ya bloqueado (el cliente Redis no
// tiene ContextTimeoutEnabled activado): el shutdown queda acotado por
// este valor como peor caso, no es instantáneo ante SIGTERM/SIGINT.
const claimTimeout = 5 * time.Second

// infraErrorBackoff evita un hot loop si PostgreSQL está caído: cada vez
// que ClaimForProcessing falla por un error real de infraestructura (no
// un simple "ya estaba tomado"), se espera este tiempo antes de continuar.
const infraErrorBackoff = 2 * time.Second

type processorRepository interface {
	ClaimForProcessing(ctx context.Context, id uuid.UUID) (Request, bool, error)
}

type processorQueue interface {
	Claim(ctx context.Context, timeout time.Duration) (uuid.UUID, bool, error)
	Ack(ctx context.Context, requestID uuid.UUID) error
	Requeue(ctx context.Context, requestID uuid.UUID) error
	ReclaimAbandoned(ctx context.Context) (int, error)
}

type Processor struct {
	repo  processorRepository
	queue processorQueue
}

func NewProcessor(repo processorRepository, queue processorQueue) *Processor {
	return &Processor{repo: repo, queue: queue}
}

// Run recupera primero cualquier trabajo abandonado por una corrida
// anterior de este mismo worker y después entra al loop principal hasta
// que ctx se cancele.
func (p *Processor) Run(ctx context.Context) {
	reclaimed, err := p.queue.ReclaimAbandoned(ctx)
	if err != nil {
		log.Printf("error recuperando trabajos abandonados: %v", err)
	} else if reclaimed > 0 {
		log.Printf("se recuperaron %d trabajos abandonados en processing", reclaimed)
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		if err := p.processOne(ctx); err != nil {
			log.Printf("error procesando un trabajo: %v", err)
		}
	}
}

// processOne ejecuta un ciclo: reclamar un request_id de la cola,
// intentar la transición a PROCESSING en PostgreSQL, y resolver
// el estado del mensaje en Redis según el resultado.
func (p *Processor) processOne(ctx context.Context) error {
	requestID, ok, err := p.queue.Claim(ctx, claimTimeout)
	if err != nil {
		return err
	}
	if !ok {
		return nil // timeout normal del BLMOVE, no había trabajo
	}

	_, claimed, err := p.repo.ClaimForProcessing(ctx, requestID)
	if err != nil {
		// Error real de infraestructura (ej. PostgreSQL caído): el mensaje
		// ya fue movido a processing por BLMOVE y no se puede perder. Se
		// devuelve a pending para reintentar sin esperar un reinicio del
		// worker, y no se incrementa attempts porque no hubo un intento
		// real de procesamiento (ClaimForProcessing nunca llegó a
		// completar el UPDATE).
		if requeueErr := p.queue.Requeue(ctx, requestID); requeueErr != nil {
			log.Printf("error reencolando %s tras fallo de infraestructura: %v", requestID, requeueErr)
		}
		select {
		case <-ctx.Done():
		case <-time.After(infraErrorBackoff):
		}
		return err
	}

	// claimed=false: la request no existe o ya está en un estado terminal
	// (COMPLETED/FAILED): duplicado en la cola o ya procesada. No es un
	// error: se ackea igual, porque no hay nada más que hacer con este
	// mensaje.
	if !claimed {
		log.Printf("request %s ya estaba en un estado terminal o no existe, se descarta el mensaje", requestID)
	}

	if err := p.queue.Ack(ctx, requestID); err != nil {
		return err
	}
	return nil
}
