// Package interests guarda la colección "Me interesa": películas que el usuario
// quiere ver o explorar. Es una categoría propia, distinta de las favoritas
// (le gustan especialmente) y de las vistas (ya las vio): una misma película
// puede estar en varias y ninguna se convierte en otra automáticamente.
package interests

import (
	"errors"
	"time"
)

// Interest es el snapshot mínimo de una película que le interesa al usuario
// (mismo criterio que likes y watched). PosterPath es nullable.
type Interest struct {
	TMDBMovieID int
	Title       string
	PosterPath  *string
	CreatedAt   time.Time
}

var (
	ErrInvalidTMDBMovieID = errors.New("tmdb_movie_id inválido")
	ErrInvalidTitle       = errors.New("title requerido")
)
