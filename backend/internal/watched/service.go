package watched

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// watchRepository es la interfaz mínima que Service necesita de la
// persistencia (mismo criterio que en likes). *Repository la satisface.
type watchRepository interface {
	Upsert(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string, rating *int) (Watch, error)
	Delete(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error
	ClearRating(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error
	ListByUser(ctx context.Context, userID uuid.UUID) ([]Watch, error)
}

type Service struct {
	repo watchRepository
}

func NewService(repo watchRepository) *Service {
	return &Service{repo: repo}
}

// MarkWatched marca la película como vista. Con rating (1 a 5) además la puntúa,
// lo que implica marcarla como vista; sin rating conserva la puntuación previa.
func (s *Service) MarkWatched(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string, rating *int) (Watch, error) {
	if tmdbMovieID <= 0 {
		return Watch{}, ErrInvalidTMDBMovieID
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return Watch{}, ErrInvalidTitle
	}
	if rating != nil && (*rating < MinRating || *rating > MaxRating) {
		return Watch{}, ErrInvalidRating
	}
	return s.repo.Upsert(ctx, userID, tmdbMovieID, title, posterPath, rating)
}

// Unwatch quita la película de vistas, junto con su puntuación.
func (s *Service) Unwatch(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	if tmdbMovieID <= 0 {
		return ErrInvalidTMDBMovieID
	}
	return s.repo.Delete(ctx, userID, tmdbMovieID)
}

// ClearRating quita únicamente la puntuación; la película sigue como vista.
func (s *Service) ClearRating(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	if tmdbMovieID <= 0 {
		return ErrInvalidTMDBMovieID
	}
	return s.repo.ClearRating(ctx, userID, tmdbMovieID)
}

func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]Watch, error) {
	return s.repo.ListByUser(ctx, userID)
}
