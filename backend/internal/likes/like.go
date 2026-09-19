package likes

import "time"

// Like es el snapshot mínimo de una película likeada por un usuario.
// PosterPath es nullable: TMDB no siempre tiene poster, y el snapshot
// debe preservar esa ausencia en vez de reemplazarla por un valor vacío.
type Like struct {
	TMDBMovieID int
	Title       string
	PosterPath  *string
	CreatedAt   time.Time
}

// MinFavoritesForRecommendation es la cantidad mínima de favoritas para poder
// solicitar una recomendación (y para completar el onboarding).
const MinFavoritesForRecommendation = 5
