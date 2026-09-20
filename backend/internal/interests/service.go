package interests

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// interestRepository es la interfaz mínima que Service necesita de la
// persistencia (mismo criterio que en likes). *Repository la satisface.
type interestRepository interface {
	Upsert(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Interest, error)
	Delete(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error
	ListByUser(ctx context.Context, userID uuid.UUID) ([]Interest, error)
}

type Service struct {
	repo interestRepository
}

func NewService(repo interestRepository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Add(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Interest, error) {
	if tmdbMovieID <= 0 {
		return Interest{}, ErrInvalidTMDBMovieID
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return Interest{}, ErrInvalidTitle
	}
	return s.repo.Upsert(ctx, userID, tmdbMovieID, title, posterPath)
}

func (s *Service) Remove(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	if tmdbMovieID <= 0 {
		return ErrInvalidTMDBMovieID
	}
	return s.repo.Delete(ctx, userID, tmdbMovieID)
}

func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]Interest, error) {
	return s.repo.ListByUser(ctx, userID)
}
