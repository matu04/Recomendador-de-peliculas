package recommendations

import (
	"context"
	"errors"
	"log"

	"github.com/google/uuid"
)

// ErrEnqueueFailed indica que la solicitud se creó en PostgreSQL pero no
// se pudo encolar en Redis. La solicitud queda marcada FAILED.
var ErrEnqueueFailed = errors.New("no se pudo encolar la solicitud")

type serviceRepository interface {
	Create(ctx context.Context, userID uuid.UUID) (Request, error)
	MarkFailed(ctx context.Context, id uuid.UUID, lastError string) (bool, error)
	GetByIDForUser(ctx context.Context, id, userID uuid.UUID) (Request, error)
}

type serviceQueue interface {
	Enqueue(ctx context.Context, requestID uuid.UUID) error
}

type Service struct {
	repo  serviceRepository
	queue serviceQueue
}

func NewService(repo serviceRepository, queue serviceQueue) *Service {
	return &Service{repo: repo, queue: queue}
}

// CreateRequest inserta la solicitud y la encola. Si el enqueue falla, la
// solicitud queda persistida como FAILED (ver diseño aprobado en §5): no
// se revierte el insert, para conservar un rastro auditable en lugar de
// dejar un request "fantasma" en PENDING que nadie va a procesar nunca.
func (s *Service) CreateRequest(ctx context.Context, userID uuid.UUID) (Request, error) {
	req, err := s.repo.Create(ctx, userID)
	if err != nil {
		return Request{}, err
	}

	if err := s.queue.Enqueue(ctx, req.ID); err != nil {
		log.Printf("error encolando request %s: %v", req.ID, err)
		if _, markErr := s.repo.MarkFailed(ctx, req.ID, "error interno al encolar la solicitud"); markErr != nil {
			log.Printf("error marcando FAILED la request %s tras fallo de enqueue: %v", req.ID, markErr)
		}
		return req, ErrEnqueueFailed
	}

	return req, nil
}

func (s *Service) GetStatus(ctx context.Context, userID, requestID uuid.UUID) (Request, error) {
	return s.repo.GetByIDForUser(ctx, requestID, userID)
}
