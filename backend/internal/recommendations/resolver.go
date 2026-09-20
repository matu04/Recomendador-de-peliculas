package recommendations

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
	"unicode"

	"backend/internal/movies"
)

// maxYearDistance es cuántos años puede diferir el estreno de TMDB del
// release_year sugerido. Los modelos suelen errar por uno (estreno de
// festival vs. estreno comercial, o por región). Es una tolerancia, no un
// empate: a igual título, el año exacto siempre gana (ver identify).
const maxYearDistance = 1

const (
	// dominantMinVotes y dominantVoteRatio definen cuándo un candidato "gana por
	// votos" entre otros igualmente identificados: debe tener al menos
	// dominantMinVotes votos y dominantVoteRatio veces los de cada rival. Con
	// duplicados homónimos del mismo año, la película conocida tiene órdenes de
	// magnitud más votos que una ficha obscura; con votos parecidos no hay ventaja.
	dominantMinVotes  = 100
	dominantVoteRatio = 10
)

var (
	// ErrMovieNotResolved indica que TMDB no devolvió ninguna película que
	// corresponda de forma confiable a la Suggestion: sin resultados o ninguno
	// con título y año compatibles. Un nuevo intento con Groq podría proponer
	// otra película.
	ErrMovieNotResolved = errors.New("no se pudo resolver la sugerencia contra TMDB")

	// ErrAlreadyLiked indica que la película resuelta ya está entre los
	// likes del usuario. La comparación es por tmdb_movie_id, nunca por
	// título.
	ErrAlreadyLiked = errors.New("la película sugerida ya está en los likes del usuario")

	// ErrAlreadyWatched indica que la película resuelta ya está entre las vistas
	// del usuario (por tmdb_movie_id).
	ErrAlreadyWatched = errors.New("la película sugerida ya fue vista por el usuario")

	// ErrNotInterested indica que el usuario marcó "no me interesa" sobre la
	// película resuelta en una recomendación anterior (por tmdb_movie_id).
	ErrNotInterested = errors.New("el usuario marcó que la película sugerida no le interesa")

	// ErrAlreadyInterested indica que la película resuelta ya está guardada en
	// "Me interesa" y la petición no la pidió exactamente. Es una exclusión suave:
	// se levanta cuando el usuario pide justo esa película.
	ErrAlreadyInterested = errors.New("la película sugerida ya está guardada como de interés")

	// ErrAlreadyRecommended indica que la película ya se le recomendó al usuario con
	// los mismos criterios (ánimo, duración y nota). Es una exclusión suave, como la de
	// "Me interesa": se levanta si la petición pide exactamente esa película.
	ErrAlreadyRecommended = errors.New("la película sugerida ya se recomendó con los mismos criterios")

	// ErrExcludedByNote indica que la petición del usuario pide expresamente no
	// recibir esa película ("no quiero ver X").
	ErrExcludedByNote = errors.New("la petición del usuario excluye la película sugerida")

	// ErrAvoidedGenre indica que la película resuelta pertenece a un género que
	// el usuario pidió evitar. La comparación es por ID de género de TMDB.
	ErrAvoidedGenre = errors.New("la película sugerida pertenece a un género que el usuario quiere evitar")

	// ErrGenresUnverifiable indica que el usuario pidió evitar géneros y TMDB no
	// informa los de la película: no se puede comprobar la restricción y, por eso,
	// no se acepta.
	ErrGenresUnverifiable = errors.New("no se pueden verificar los géneros de la película sugerida")
)

// Exclusions son las películas que no se pueden recomendar, todas por ID de TMDB
// (nunca por título): favoritas, vistas y las marcadas "no me interesa".
type Exclusions struct {
	FavoriteIDs      []int
	WatchedIDs       []int
	NotInterestedIDs []int
	// InterestedIDs son las de "Me interesa": se excluyen salvo que la sugerencia
	// sea un pedido directo del usuario (Suggestion.DirectRequest).
	InterestedIDs []int
	// RecommendedIDs son las ya recomendadas con los mismos criterios: repetir una
	// solicitud debe proponer otra película.
	RecommendedIDs []int
	// Note es la petición del usuario; solo se usa para detectar una exclusión
	// explícita ("no quiero X"), nunca para elegir la película.
	Note string
}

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
//	Resolver:     película + likes + géneros a evitar -> Recommendation, o error
type Resolver struct {
	search movieSearcher
	// pick devuelve un índice en [0, n). Es la ÚNICA fuente de azar del resolver y
	// se inyecta en los tests para que el sorteo sea determinista.
	pick func(n int) int
}

func NewResolver(search movieSearcher) *Resolver {
	return newResolver(search, rand.IntN)
}

func newResolver(search movieSearcher, pick func(n int) int) *Resolver {
	return &Resolver{search: search, pick: pick}
}

// Resolve identifica en TMDB la película sugerida, descarta lo que el usuario
// no quiere recibir y entrega una película válida o rechaza la sugerencia.
//
// Reglas, en orden (todas con los datos de UNA sola búsqueda, sin llamadas extra):
//
//  1. Identificación (identify): se aceptan candidatos con el título (o el título
//     original) igual tras normalizar y un año a lo sumo maxYearDistance del
//     sugerido. Se agrupan en niveles de confianza y solo cuenta el MEJOR nivel:
//     año exacto antes que vecino, coincidencia con `title` antes que solo con
//     `original_title`, y texto idéntico antes que solo normalizado. Un candidato
//     de un nivel peor nunca reemplaza a uno mejor.
//  2. Restricciones: dentro de ese nivel se descartan los candidatos que ya son
//     favoritos, ya fueron vistos o el usuario marcó "no me interesa" (todo por
//     ID de TMDB), y los que incumplen los géneros a evitar (o no permiten
//     verificarlos, si hay géneros a evitar). Si TODOS los del mejor nivel quedan
//     descartados, se rechaza la sugerencia: no se cae a un nivel peor, porque
//     sería entregar otra película distinta de la que el modelo propuso.
//  3. Si queda uno, se devuelve.
//  4. Si quedan varios: gana el que tiene muchos más votos (chooseAmong); y solo si
//     siguen indistinguibles, como ÚLTIMA instancia, se sortea entre ellos.
//
// Errores posibles:
//   - ErrMovieNotResolved: ningún candidato identificado.
//   - ErrAlreadyLiked, ErrAlreadyWatched, ErrNotInterested, ErrAvoidedGenre o
//     ErrGenresUnverifiable: había candidatos identificados pero todos quedaron
//     descartados (en ese orden de prioridad).
//   - un error que envuelve movies.ErrUpstream si TMDB falló; si además
//     envuelve movies.ErrUpstreamPermanent es definitivo (credenciales,
//     parámetros), y si no, temporal.
//   - el error de contexto si el ctx del llamador terminó.
//
// El Recommendation devuelto toma tmdb_movie_id, title y poster_path de TMDB
// (fuente de verdad) y conserva el reasoning de la Suggestion tal cual.
func (r *Resolver) Resolve(ctx context.Context, suggestion Suggestion, exclusions Exclusions, avoidedGenreIDs []int) (Recommendation, error) {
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

	tier := identify(candidates, suggestion.Title, wantedTitle, suggestion.ReleaseYear)
	if len(tier) == 0 {
		return Recommendation{}, ErrMovieNotResolved
	}

	valid, exclusion := applyRestrictions(tier, exclusions, avoidedGenreIDs, suggestion.DirectRequest)
	if len(valid) == 0 {
		return Recommendation{}, exclusion
	}

	best := r.chooseAmong(valid)
	return Recommendation{
		TMDBMovieID: best.ID,
		Title:       best.Title,
		PosterPath:  best.PosterPath,
		Reasoning:   suggestion.Reasoning,
	}, nil
}

// match es un candidato con su nivel de identificación. Menor es mejor en
// yearDistance; mayor es mejor en titleRank y exactText.
type match struct {
	movies.SearchCandidate
	yearDistance int
	titleRank    int  // 2: coincide `title`; 1: coincide solo `original_title`
	exactText    bool // el texto coincide tal cual (ignorando mayúsculas), no solo normalizado
}

func (m match) sameTier(o match) bool {
	return m.yearDistance == o.yearDistance && m.titleRank == o.titleRank && m.exactText == o.exactText
}

// betterThan compara niveles: primero el año (el dato más discriminante), luego
// de qué campo coincide el título y por último si el texto es idéntico.
func (m match) betterThan(o match) bool {
	if m.yearDistance != o.yearDistance {
		return m.yearDistance < o.yearDistance
	}
	if m.titleRank != o.titleRank {
		return m.titleRank > o.titleRank
	}
	return m.exactText && !o.exactText
}

// identify devuelve los candidatos del MEJOR nivel de identificación (sin IDs
// repetidos), o ninguno si no hay ninguno plausible. Un candidato es plausible si:
//  1. su ID es válido (> 0);
//  2. su title u original_title coincide con el pedido tras normalizar
//     (igualdad exacta sobre una forma canónica, no fuzzy);
//  3. su release_date es una fecha válida cuyo año dista como máximo
//     maxYearDistance de wantedYear.
func identify(candidates []movies.SearchCandidate, rawTitle, wantedTitle string, wantedYear int) []match {
	bestByID := map[int]match{}
	for _, c := range candidates {
		if c.ID <= 0 {
			continue
		}
		m := match{SearchCandidate: c}
		switch {
		case normalizeTitle(c.Title) == wantedTitle:
			m.titleRank = 2
			m.exactText = strings.EqualFold(strings.TrimSpace(c.Title), strings.TrimSpace(rawTitle))
		case normalizeTitle(c.OriginalTitle) == wantedTitle:
			m.titleRank = 1
			m.exactText = strings.EqualFold(strings.TrimSpace(c.OriginalTitle), strings.TrimSpace(rawTitle))
		default:
			continue
		}
		year, ok := releaseYear(c.ReleaseDate)
		if !ok {
			continue
		}
		m.yearDistance = max(year-wantedYear, wantedYear-year)
		if m.yearDistance > maxYearDistance {
			continue
		}
		if previous, seen := bestByID[c.ID]; !seen || m.betterThan(previous) {
			bestByID[c.ID] = m
		}
	}

	var top []match
	for _, m := range bestByID {
		switch {
		case len(top) == 0 || m.betterThan(top[0]):
			top = []match{m}
		case m.sameTier(top[0]):
			top = append(top, m)
		}
	}
	// Orden estable (por ID): el resultado no depende del orden de TMDB ni del mapa.
	slices.SortFunc(top, func(a, b match) int { return a.ID - b.ID })
	return top
}

// applyRestrictions separa los candidatos válidos de los descartados. Si no
// queda ninguno válido, devuelve el motivo de exclusión de mayor prioridad
// (favorita, vista, no me interesa, género a evitar, géneros no verificables).
// Solo los válidos llegan a chooseAmong: un excluido nunca entra al sorteo.
func applyRestrictions(tier []match, exclusions Exclusions, avoidedGenreIDs []int, directRequest bool) (valid []match, exclusion error) {
	rank := func(err error) int {
		switch err {
		case ErrAlreadyLiked:
			return 7
		case ErrAlreadyWatched:
			return 6
		case ErrNotInterested:
			return 5
		case ErrExcludedByNote:
			return 4
		case ErrAlreadyInterested, ErrAlreadyRecommended:
			return 3
		case ErrAvoidedGenre:
			return 2
		default:
			return 1
		}
	}
	for _, m := range tier {
		reason := restriction(m, exclusions, avoidedGenreIDs, directRequest)
		if reason == nil {
			valid = append(valid, m)
			continue
		}
		if exclusion == nil || rank(reason) > rank(exclusion) {
			exclusion = reason
		}
	}
	return valid, exclusion
}

// restriction devuelve por qué un candidato no puede entregarse, o nil si puede.
func restriction(m match, exclusions Exclusions, avoidedGenreIDs []int, directRequest bool) error {
	// Por ID de TMDB, nunca por título.
	switch {
	case slices.Contains(exclusions.FavoriteIDs, m.ID):
		return ErrAlreadyLiked
	case slices.Contains(exclusions.WatchedIDs, m.ID):
		return ErrAlreadyWatched
	case slices.Contains(exclusions.NotInterestedIDs, m.ID):
		return ErrNotInterested
	}
	// "No quiero X" dicho por el usuario en su petición.
	if noteExcludesTitle(exclusions.Note, m.Title, m.OriginalTitle) {
		return ErrExcludedByNote
	}
	// "Me interesa": ya la tiene guardada; solo se vuelve a recomendar si pidió
	// exactamente esa película.
	if !directRequest && slices.Contains(exclusions.InterestedIDs, m.ID) {
		return ErrAlreadyInterested
	}
	if !directRequest && slices.Contains(exclusions.RecommendedIDs, m.ID) {
		return ErrAlreadyRecommended
	}
	// Géneros a evitar. Sin géneros a evitar no hay restricción (y la falta de
	// metadatos no bloquea). Con ellos, la película debe poder verificarse: si TMDB
	// no informa sus géneros no se acepta automáticamente.
	if len(avoidedGenreIDs) > 0 {
		if len(m.GenreIDs) == 0 {
			return ErrGenresUnverifiable
		}
		if hasAny(m.GenreIDs, avoidedGenreIDs) {
			return ErrAvoidedGenre
		}
	}
	return nil
}

// chooseAmong elige entre candidatos válidos que quedaron en el mismo nivel de
// identificación y cumplen todas las restricciones (valid ya viene ordenado por ID).
//
//  1. Uno solo: es ese.
//  2. Si uno tiene muchos más votos que todos los demás (dominantMinVotes y
//     dominantVoteRatio), gana: es la película conocida frente a fichas homónimas.
//  3. ÚLTIMA instancia: siguen indistinguibles, se sortea entre ELLOS. El sorteo
//     nunca ve candidatos descartados ni de otro nivel, y no hace ninguna llamada
//     externa.
func (r *Resolver) chooseAmong(valid []match) match {
	if len(valid) == 1 {
		return valid[0]
	}
	if dominant, ok := dominantByVotes(valid); ok {
		return dominant
	}
	ids := make([]int, len(valid))
	for i, m := range valid {
		ids[i] = m.ID
	}
	// Solo IDs públicos de TMDB: sirve para auditar el sorteo sin volcar datos.
	log.Printf("resolver: %d candidatos indistinguibles y válidos (TMDB ids %v): se elige uno al azar", len(valid), ids)
	index := r.pick(len(valid))
	if index < 0 || index >= len(valid) {
		index = ((index % len(valid)) + len(valid)) % len(valid)
	}
	return valid[index]
}

// dominantByVotes devuelve el candidato con muchos más votos que todos los demás.
func dominantByVotes(valid []match) (match, bool) {
	top := valid[0]
	for _, m := range valid[1:] {
		if m.VoteCount > top.VoteCount {
			top = m
		}
	}
	if top.VoteCount < dominantMinVotes {
		return match{}, false
	}
	for _, m := range valid {
		if m.ID != top.ID && top.VoteCount < dominantVoteRatio*m.VoteCount {
			return match{}, false
		}
	}
	return top, true
}

// hasAny indica si algún elemento de ids figura en wanted.
func hasAny(ids, wanted []int) bool {
	for _, id := range ids {
		if slices.Contains(wanted, id) {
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
