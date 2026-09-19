package likes

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
)

var (
	ErrInvalidTMDBMovieID = errors.New("tmdb_movie_id inválido")
	ErrInvalidTitle       = errors.New("title requerido")
)

// likeRepository es la interfaz mínima que Service necesita de la
// persistencia. Se define del lado consumidor (este paquete) para poder
// testear el Service con un fake, sin depender de PostgreSQL.
// *Repository la satisface sin cambios.
type likeRepository interface {
	Upsert(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Like, error)
	Delete(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error
	ListByUser(ctx context.Context, userID uuid.UUID) ([]Like, error)
	CountByUser(ctx context.Context, userID uuid.UUID) (int, error)
}

type Service struct {
	repo likeRepository
}

func NewService(repo likeRepository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Like(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Like, error) {
	if tmdbMovieID <= 0 {
		return Like{}, ErrInvalidTMDBMovieID
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return Like{}, ErrInvalidTitle
	}
	return s.repo.Upsert(ctx, userID, tmdbMovieID, title, posterPath)
}

func (s *Service) Unlike(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	if tmdbMovieID <= 0 {
		return ErrInvalidTMDBMovieID
	}
	return s.repo.Delete(ctx, userID, tmdbMovieID)
}

func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]Like, error) {
	return s.repo.ListByUser(ctx, userID)
}

// Count devuelve cuántas películas favoritas tiene el usuario.
func (s *Service) Count(ctx context.Context, userID uuid.UUID) (int, error) {
	return s.repo.CountByUser(ctx, userID)
}
