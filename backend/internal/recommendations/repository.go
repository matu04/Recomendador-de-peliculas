package recommendations

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("solicitud no encontrada")

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Create(ctx context.Context, userID uuid.UUID) (Request, error) {
	req, err := scanRequest(r.pool.QueryRow(ctx,
		`INSERT INTO recommendation_requests (user_id)
		 VALUES ($1)
		 RETURNING id, user_id, status, attempts, last_error, created_at, updated_at`,
		userID,
	))
	if err != nil {
		return Request{}, err
	}
	return req, nil
}

// MarkFailed marca como FAILED una solicitud que todavía está PENDING. Se
// usa exclusivamente para el caso "el enqueue inicial en Redis falló": la
// solicitud nunca llegó a ser tomada por un worker.
func (r *Repository) MarkFailed(ctx context.Context, id uuid.UUID, lastError string) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE recommendation_requests
		 SET status = 'FAILED'::recommendation_status, last_error = $2, updated_at = now()
		 WHERE id = $1 AND status = 'PENDING'::recommendation_status`,
		id, lastError,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ClaimForProcessing es la transición atómica PENDING -> PROCESSING. El
// WHERE status='PENDING' es lo que garantiza que, aun con múltiples
// llamadas concurrentes para el mismo id (duplicados en la cola, o en el
// futuro múltiples workers), como mucho una sola transición prospera.
// Incrementa attempts porque representa el comienzo de un intento real de
// procesamiento.
func (r *Repository) ClaimForProcessing(ctx context.Context, id uuid.UUID) (Request, bool, error) {
	req, err := scanRequest(r.pool.QueryRow(ctx,
		`UPDATE recommendation_requests
		 SET status = 'PROCESSING'::recommendation_status, attempts = attempts + 1, updated_at = now()
		 WHERE id = $1 AND status = 'PENDING'::recommendation_status
		 RETURNING id, user_id, status, attempts, last_error, created_at, updated_at`,
		id,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Request{}, false, nil
		}
		return Request{}, false, err
	}
	return req, true, nil
}

// GetByIDForUser devuelve ErrNotFound tanto si el id no existe como si
// pertenece a otro usuario: el caller no debe poder distinguir ambos
// casos (mismo criterio ya usado en likes).
func (r *Repository) GetByIDForUser(ctx context.Context, id, userID uuid.UUID) (Request, error) {
	req, err := scanRequest(r.pool.QueryRow(ctx,
		`SELECT id, user_id, status, attempts, last_error, created_at, updated_at
		 FROM recommendation_requests
		 WHERE id = $1 AND user_id = $2`,
		id, userID,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Request{}, ErrNotFound
		}
		return Request{}, err
	}
	return req, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRequest(row rowScanner) (Request, error) {
	var req Request
	var status string
	err := row.Scan(&req.ID, &req.UserID, &status, &req.Attempts, &req.LastError, &req.CreatedAt, &req.UpdatedAt)
	if err != nil {
		return Request{}, err
	}
	req.Status = Status(status)
	return req, nil
}
