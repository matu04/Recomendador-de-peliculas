package recommendations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"backend/internal/likes"
	"backend/internal/movies"
)

// maxYearDistance es cuántos años puede diferir el estreno de TMDB del
// release_year sugerido. Los modelos suelen errar por uno (estreno de
// festival vs. estreno comercial, o por región). Es una tolerancia, no un
// empate: a igual título, el año exacto siempre gana (ver selectCandidate).
const maxYearDistance = 1

var (
	// ErrMovieNotResolved indica que TMDB no devolvió una película que
	// corresponda de forma confiable a la Suggestion: sin resultados, ninguno
	// con título y año compatibles, o más de una película igualmente
	// plausible (identidad incierta: no se persiste). Un nuevo intento con
	// Groq podría proponer otra película.
	ErrMovieNotResolved = errors.New("no se pudo resolver la sugerencia contra TMDB")

	// ErrAlreadyLiked indica que la película resuelta ya está entre los
	// likes del usuario. La comparación es por tmdb_movie_id, nunca por
	// título.
	ErrAlreadyLiked = errors.New("la película sugerida ya está en los likes del usuario")
)

// movieSearcher es lo único que el Resolver necesita de TMDB. Se define del
// lado consumidor (como en movies.Service) para testear sin red;
// *movies.TMDBProvider lo satisface.
type movieSearcher interface {
	SearchCandidates(ctx context.Context, query string) ([]movies.SearchCandidate, error)
}

// Resolver convierte una Suggestion del modelo en una película real
// identificada por su tmdb_movie_id. Reparto de responsabilidades:
//
//	GroqProvider: gustos     -> propuesta semántica (título, año, motivo)
//	TMDB:         propuesta  -> película real e ID confiable
//	Resolver:     película + likes -> Recommendation aceptable, o error
type Resolver struct {
	search movieSearcher
}

func NewResolver(search movieSearcher) *Resolver {
	return &Resolver{search: search}
}

// Resolve busca la Suggestion en TMDB, elige el candidato que la representa
// y verifica que no esté likeado.
//
// Errores posibles:
//   - ErrMovieNotResolved (incluida la ambigüedad) y ErrAlreadyLiked: la
//     sugerencia no sirve.
//   - un error que envuelve movies.ErrUpstream si TMDB falló; si además
//     envuelve movies.ErrUpstreamPermanent es definitivo (credenciales,
//     parámetros), y si no, temporal.
//   - el error de contexto si el ctx del llamador terminó.
//
// El Recommendation devuelto toma tmdb_movie_id, title y poster_path de TMDB
// (fuente de verdad) y conserva el reasoning de la Suggestion tal cual.
func (r *Resolver) Resolve(ctx context.Context, suggestion Suggestion, liked []likes.Like) (Recommendation, error) {
	wantedTitle := normalizeTitle(suggestion.Title)
	if wantedTitle == "" {
		return Recommendation{}, ErrMovieNotResolved
	}

	candidates, err := r.search.SearchCandidates(ctx, strings.TrimSpace(suggestion.Title))
	if err != nil {
		// Un ctx terminado no es un fallo de TMDB (shutdown, deadline propio).
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Recommendation{}, ctxErr
		}
		return Recommendation{}, fmt.Errorf("buscando en TMDB: %w", err)
	}

	best, err := selectCandidate(candidates, wantedTitle, suggestion.ReleaseYear)
	if err != nil {
		return Recommendation{}, err
	}

	// La exclusión se decide SOLO por ID y SOLO sobre la película ya
	// resuelta sin ambigüedad. Si es un like, se rechaza la sugerencia: no se
	// pasa a otro candidato, porque sería elegir otra película para
	// satisfacer la exclusión en vez de la que el modelo propuso.
	for _, l := range liked {
		if l.TMDBMovieID == best.ID {
			return Recommendation{}, ErrAlreadyLiked
		}
	}

	return Recommendation{
		TMDBMovieID: best.ID,
		Title:       best.Title,
		PosterPath:  best.PosterPath,
		Reasoning:   suggestion.Reasoning,
	}, nil
}

// selectCandidate elige el candidato que representa la Suggestion, o falla
// si no hay ninguno confiable. Un candidato es plausible si:
//  1. su ID es válido (> 0);
//  2. su title u original_title coincide con el pedido tras normalizar
//     (igualdad exacta, no fuzzy);
//  3. su release_date es una fecha válida cuyo año dista como máximo
//     maxYearDistance de wantedYear.
//
// De los plausibles solo cuentan los de MENOR distancia de año (el año
// exacto gana a los vecinos). Se deduplican por ID y:
//   - queda exactamente un ID: es la película;
//   - no queda ninguno: ErrMovieNotResolved;
//   - quedan dos o más IDs distintos: ErrMovieNotResolved (ambigüedad).
//
// Ante la ambigüedad NO se desempata por popularidad, votos, ID ni orden de
// TMDB: la prioridad es no persistir una identidad incierta. Como no hay
// elección arbitraria, el resultado no depende del orden de los resultados.
func selectCandidate(candidates []movies.SearchCandidate, wantedTitle string, wantedYear int) (movies.SearchCandidate, error) {
	bestDistance := maxYearDistance + 1
	var atBest []movies.SearchCandidate // IDs distintos a la menor distancia

	for _, c := range candidates {
		if c.ID <= 0 {
			continue
		}
		if normalizeTitle(c.Title) != wantedTitle && normalizeTitle(c.OriginalTitle) != wantedTitle {
			continue
		}
		year, ok := releaseYear(c.ReleaseDate)
		if !ok {
			continue
		}
		distance := max(year-wantedYear, wantedYear-year)
		if distance > maxYearDistance {
			continue
		}

		if distance < bestDistance {
			bestDistance = distance
			atBest = atBest[:0]
		}
		if distance == bestDistance && !containsID(atBest, c.ID) {
			atBest = append(atBest, c)
		}
	}

	switch len(atBest) {
	case 0:
		return movies.SearchCandidate{}, ErrMovieNotResolved
	case 1:
		return atBest[0], nil
	default:
		// Solo el conteo: sirve para diagnosticar sin volcar datos de TMDB.
		return movies.SearchCandidate{}, fmt.Errorf("%w: %d candidatos igualmente plausibles", ErrMovieNotResolved, len(atBest))
	}
}

func containsID(candidates []movies.SearchCandidate, id int) bool {
	for _, c := range candidates {
		if c.ID == id {
			return true
		}
	}
	return false
}

// releaseYear extrae el año de una release_date de TMDB ("2006-01-02").
// Devuelve ok=false si está vacía o no es una fecha válida: sin un año
// verificable el candidato no se puede desambiguar y se descarta.
func releaseYear(releaseDate string) (int, bool) {
	t, err := time.Parse(time.DateOnly, releaseDate)
	if err != nil {
		return 0, false
	}
	return t.Year(), true
}

// normalizeTitle deja solo letras y dígitos en minúscula separados por un
// espacio, para que "Spider-Man: Into the Spider-Verse" y "spider man into
// the spider verse" coincidan. No quita acentos ni hace coincidencias
// aproximadas: es igualdad exacta sobre una forma canónica simple.
func normalizeTitle(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
