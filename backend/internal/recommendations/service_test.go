package recommendations

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeRepository struct {
	createResult     Request
	createErr        error
	markFailedCalled bool
	markFailedID     uuid.UUID
	markFailedErr    error
	getResult        Request
	getErr           error
}

func (f *fakeRepository) Create(ctx context.Context, userID uuid.UUID) (Request, error) {
	if f.createErr != nil {
		return Request{}, f.createErr
	}
	req := f.createResult
	req.UserID = userID
	return req, nil
}

func (f *fakeRepository) MarkFailed(ctx context.Context, id uuid.UUID, lastError string) (bool, error) {
	f.markFailedCalled = true
	f.markFailedID = id
	return true, f.markFailedErr
}

func (f *fakeRepository) GetByIDForUser(ctx context.Context, id, userID uuid.UUID) (Request, error) {
	if f.getErr != nil {
		return Request{}, f.getErr
	}
	return f.getResult, nil
}

type fakeQueue struct {
	enqueueErr    error
	enqueuedWith  uuid.UUID
	enqueueCalled bool
}

func (f *fakeQueue) Enqueue(ctx context.Context, requestID uuid.UUID) error {
	f.enqueueCalled = true
	f.enqueuedWith = requestID
	return f.enqueueErr
}

func TestService_CreateRequest_Success(t *testing.T) {
	id := uuid.New()
	repo := &fakeRepository{createResult: Request{ID: id, Status: StatusPending}}
	queue := &fakeQueue{}
	svc := NewService(repo, queue)

	userID := uuid.New()
	req, err := svc.CreateRequest(context.Background(), userID)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if req.ID != id || req.UserID != userID {
		t.Fatalf("request inesperada: %+v", req)
	}
	if !queue.enqueueCalled || queue.enqueuedWith != id {
		t.Fatalf("se esperaba Enqueue llamado con %v, fue %v (called=%v)", id, queue.enqueuedWith, queue.enqueueCalled)
	}
	if repo.markFailedCalled {
		t.Fatal("no debería haberse llamado a MarkFailed en el camino feliz")
	}
}

func TestService_CreateRequest_RepositoryError(t *testing.T) {
	repoErr := errors.New("db down")
	repo := &fakeRepository{createErr: repoErr}
	queue := &fakeQueue{}
	svc := NewService(repo, queue)

	_, err := svc.CreateRequest(context.Background(), uuid.New())
	if !errors.Is(err, repoErr) {
		t.Fatalf("se esperaba que el error del repositorio se propague, fue %v", err)
	}
	if queue.enqueueCalled {
		t.Fatal("no debería intentarse encolar si el insert falló")
	}
}

func TestService_CreateRequest_EnqueueFailure_MarksFailed(t *testing.T) {
	id := uuid.New()
	repo := &fakeRepository{createResult: Request{ID: id, Status: StatusPending}}
	queue := &fakeQueue{enqueueErr: ErrQueue}
	svc := NewService(repo, queue)

	req, err := svc.CreateRequest(context.Background(), uuid.New())
	if !errors.Is(err, ErrEnqueueFailed) {
		t.Fatalf("se esperaba ErrEnqueueFailed, fue %v", err)
	}
	if req.ID != id {
		t.Fatalf("se esperaba que el request_id se devuelva igual con el error, fue %v", req.ID)
	}
	if !repo.markFailedCalled || repo.markFailedID != id {
		t.Fatalf("se esperaba MarkFailed llamado con %v, fue %v (called=%v)", id, repo.markFailedID, repo.markFailedCalled)
	}
}

func TestService_GetStatus_Success(t *testing.T) {
	id := uuid.New()
	repo := &fakeRepository{getResult: Request{ID: id, Status: StatusProcessing}}
	svc := NewService(repo, &fakeQueue{})

	req, err := svc.GetStatus(context.Background(), uuid.New(), id)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if req.ID != id || req.Status != StatusProcessing {
		t.Fatalf("request inesperada: %+v", req)
	}
}

func TestService_GetStatus_NotFound(t *testing.T) {
	repo := &fakeRepository{getErr: ErrNotFound}
	svc := NewService(repo, &fakeQueue{})

	_, err := svc.GetStatus(context.Background(), uuid.New(), uuid.New())
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("se esperaba ErrNotFound, fue %v", err)
	}
}
