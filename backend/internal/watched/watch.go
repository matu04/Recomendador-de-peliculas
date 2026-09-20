package watched

import (
	"errors"
	"time"
)

// Watch es el snapshot mínimo de una película vista por un usuario, con su
// puntuación opcional. PosterPath es nullable por la misma razón que en likes.
// Rating es nil cuando la película está vista pero sin puntuar.
type Watch struct {
	TMDBMovieID int
	Title       string
	PosterPath  *string
	Rating      *int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const (
	MinRating = 1
	MaxRating = 5
)

var (
	ErrInvalidTMDBMovieID = errors.New("tmdb_movie_id inválido")
	ErrInvalidTitle       = errors.New("title requerido")
	ErrInvalidRating      = errors.New("rating debe estar entre 1 y 5")
)
