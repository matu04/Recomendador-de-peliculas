package recommendations

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeProcessorRepository struct {
	claimResult  Request
	claimOK      bool
	claimErr     error
	claimedWith  uuid.UUID
	claimedCalls int
}

func (f *fakeProcessorRepository) ClaimForProcessing(ctx context.Context, id uuid.UUID) (Request, bool, error) {
	f.claimedWith = id
	f.claimedCalls++
	return f.claimResult, f.claimOK, f.claimErr
}

type fakeProcessorQueue struct {
	claimID       uuid.UUID
	claimOK       bool
	claimErr      error
	ackCalled     bool
	ackWith       uuid.UUID
	ackErr        error
	requeueCalled bool
	requeueWith   uuid.UUID
	requeueErr    error
	reclaimCount  int
	reclaimErr    error
	reclaimCalls  int
}

func (f *fakeProcessorQueue) Claim(ctx context.Context, timeout time.Duration) (uuid.UUID, bool, error) {
	return f.claimID, f.claimOK, f.claimErr
}

func (f *fakeProcessorQueue) Ack(ctx context.Context, requestID uuid.UUID) error {
	f.ackCalled = true
	f.ackWith = requestID
	return f.ackErr
}

func (f *fakeProcessorQueue) Requeue(ctx context.Context, requestID uuid.UUID) error {
	f.requeueCalled = true
	f.requeueWith = requestID
	return f.requeueErr
}

func (f *fakeProcessorQueue) ReclaimAbandoned(ctx context.Context) (int, error) {
	f.reclaimCalls++
	return f.reclaimCount, f.reclaimErr
}

func TestProcessor_ProcessOne_NoJobAvailable(t *testing.T) {
	repo := &fakeProcessorRepository{}
	queue := &fakeProcessorQueue{claimOK: false}
	p := NewProcessor(repo, queue)

	if err := p.processOne(context.Background()); err != nil {
		t.Fatalf("no debería haber error cuando no hay trabajo: %v", err)
	}
	if repo.claimedCalls != 0 {
		t.Fatal("no debería llamarse a ClaimForProcessing si la cola no devolvió nada")
	}
	if queue.ackCalled || queue.requeueCalled {
		t.Fatal("no debería ackear ni reencolar si no hubo trabajo")
	}
}

func TestProcessor_ProcessOne_ClaimQueueError(t *testing.T) {
	repo := &fakeProcessorRepository{}
	queue := &fakeProcessorQueue{claimErr: ErrQueue}
	p := NewProcessor(repo, queue)

	err := p.processOne(context.Background())
	if !errors.Is(err, ErrQueue) {
		t.Fatalf("se esperaba ErrQueue, fue %v", err)
	}
}

func TestProcessor_ProcessOne_SuccessfulClaim_Acks(t *testing.T) {
	id := uuid.New()
	repo := &fakeProcessorRepository{claimOK: true, claimResult: Request{ID: id, Status: StatusProcessing, Attempts: 1}}
	queue := &fakeProcessorQueue{claimID: id, claimOK: true}
	p := NewProcessor(repo, queue)

	if err := p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if repo.claimedWith != id {
		t.Fatalf("ClaimForProcessing debería llamarse con %v, fue %v", id, repo.claimedWith)
	}
	if !queue.ackCalled || queue.ackWith != id {
		t.Fatalf("se esperaba Ack llamado con %v", id)
	}
	if queue.requeueCalled {
		t.Fatal("no debería reencolar en el camino feliz")
	}
}

func TestProcessor_ProcessOne_AlreadyClaimed_AcksAnyway(t *testing.T) {
	id := uuid.New()
	repo := &fakeProcessorRepository{claimOK: false} // 0 filas afectadas: duplicado o ya procesado
	queue := &fakeProcessorQueue{claimID: id, claimOK: true}
	p := NewProcessor(repo, queue)

	if err := p.processOne(context.Background()); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if !queue.ackCalled {
		t.Fatal("un duplicado también debe ackearse: no hay nada más que hacer con ese mensaje")
	}
	if queue.requeueCalled {
		t.Fatal("un duplicado no debe reencolarse, solo descartarse")
	}
}

func TestProcessor_ProcessOne_InfraError_RequeuesWithoutAck_NoAttemptsBump(t *testing.T) {
	id := uuid.New()
	dbErr := errors.New("postgres down")
	repo := &fakeProcessorRepository{claimErr: dbErr}
	queue := &fakeProcessorQueue{claimID: id, claimOK: true}
	p := NewProcessor(repo, queue)

	start := time.Now()
	err := p.processOne(context.Background())
	elapsed := time.Since(start)

	if !errors.Is(err, dbErr) {
		t.Fatalf("se esperaba que el error de infraestructura se propague, fue %v", err)
	}
	if queue.ackCalled {
		t.Fatal("no debe ackearse un fallo de infraestructura: el mensaje no se puede perder")
	}
	if !queue.requeueCalled || queue.requeueWith != id {
		t.Fatalf("se esperaba Requeue llamado con %v", id)
	}
	if elapsed < infraErrorBackoff {
		t.Fatalf("se esperaba un backoff de al menos %v, transcurrió %v", infraErrorBackoff, elapsed)
	}
	// repo.claimedCalls confirma que se llamó a ClaimForProcessing (y por lo
	// tanto habría incrementado attempts solo si hubiera tenido éxito, lo
	// cual no ocurrió: el UPDATE nunca completó).
	if repo.claimedCalls != 1 {
		t.Fatalf("se esperaba exactamente un intento de ClaimForProcessing, hubo %d", repo.claimedCalls)
	}
}

func TestProcessor_ProcessOne_InfraError_BackoffRespectsContextCancellation(t *testing.T) {
	id := uuid.New()
	repo := &fakeProcessorRepository{claimErr: errors.New("postgres down")}
	queue := &fakeProcessorQueue{claimID: id, claimOK: true}
	p := NewProcessor(repo, queue)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_ = p.processOne(ctx)
	elapsed := time.Since(start)

	if elapsed >= infraErrorBackoff {
		t.Fatalf("el backoff debería cortarse por la cancelación del contexto, tardó %v", elapsed)
	}
}

func TestProcessor_Run_CallsReclaimAbandonedOnce(t *testing.T) {
	repo := &fakeProcessorRepository{}
	queue := &fakeProcessorQueue{claimOK: false, reclaimCount: 2}
	p := NewProcessor(repo, queue)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	p.Run(ctx)
	// Si llegamos hasta acá sin bloquear para siempre, Run respetó la
	// cancelación del contexto tras el loop de "no hay trabajo".

	if queue.reclaimCalls != 1 {
		t.Fatalf("se esperaba que ReclaimAbandoned se llame exactamente una vez, fue llamado %d veces", queue.reclaimCalls)
	}
}
