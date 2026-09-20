package recommendations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"backend/internal/likes"
	"backend/internal/movies"
)

// fakeSearcher reemplaza a TMDB: devuelve candidatos fijos y registra las
// consultas recibidas. Ningún test del resolver toca la red.
type fakeSearcher struct {
	candidates []movies.SearchCandidate
	err        error
	queries    []string
}

func (f *fakeSearcher) SearchCandidates(ctx context.Context, query string) ([]movies.SearchCandidate, error) {
	f.queries = append(f.queries, query)
	if f.err != nil {
		return nil, f.err
	}
	return slices.Clone(f.candidates), nil
}

func candidate(id int, title, releaseDate string) movies.SearchCandidate {
	return movies.SearchCandidate{ID: id, Title: title, OriginalTitle: title, ReleaseDate: releaseDate}
}

func candidateWithGenres(id int, title, releaseDate string, genres ...int) movies.SearchCandidate {
	c := candidate(id, title, releaseDate)
	c.GenreIDs = genres
	return c
}

func likeIDs(ids ...int) []likes.Like {
	result := make([]likes.Like, 0, len(ids))
	for _, id := range ids {
		result = append(result, likes.Like{TMDBMovieID: id, Title: fmt.Sprintf("like %d", id)})
	}
	return result
}

// exclusionsOf convierte favoritas en exclusiones (por ID).
func exclusionsOf(liked []likes.Like) Exclusions {
	var ex Exclusions
	for _, l := range liked {
		ex.FavoriteIDs = append(ex.FavoriteIDs, l.TMDBMovieID)
	}
	return ex
}

func resolve(t *testing.T, candidates []movies.SearchCandidate, s Suggestion, liked []likes.Like) (Recommendation, error) {
	t.Helper()
	return NewResolver(&fakeSearcher{candidates: candidates}).Resolve(context.Background(), s, exclusionsOf(liked), nil)
}

func suggestionOf(title string, year int) Suggestion {
	return Suggestion{Title: title, ReleaseYear: year, Reasoning: "Porque encaja con tus gustos."}
}

func TestResolver_Resolve_UnambiguousMatch(t *testing.T) {
	poster := "/blade-runner.jpg"
	c := candidate(78, "Blade Runner", "1982-06-25")
	c.PosterPath = &poster
	other := candidate(335984, "Blade Runner 2049", "2017-10-04")

	got, err := resolve(t, []movies.SearchCandidate{other, c}, suggestionOf("Blade Runner", 1982), nil)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if got.TMDBMovieID != 78 || got.Title != "Blade Runner" {
		t.Fatalf("película inesperada: %+v", got)
	}
	if got.PosterPath == nil || *got.PosterPath != poster {
		t.Fatalf("poster_path esperado %q, fue %v", poster, got.PosterPath)
	}
}

func TestResolver_Resolve_SendsTrimmedTitleToTMDB(t *testing.T) {
	searcher := &fakeSearcher{candidates: []movies.SearchCandidate{candidate(78, "Blade Runner", "1982-06-25")}}

	_, err := NewResolver(searcher).Resolve(context.Background(), suggestionOf("  Blade Runner ", 1982), Exclusions{}, nil)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(searcher.queries) != 1 || searcher.queries[0] != "Blade Runner" {
		t.Fatalf("se esperaba una única búsqueda con el título sin espacios sobrantes, fue %q", searcher.queries)
	}
}

func TestResolver_Resolve_PreservesReasoningExactly(t *testing.T) {
	reasoning := "Comparte \"ciencia ficción\" noir.\nTambién la banda sonora de Vangelis (¡ñandú!)."
	s := Suggestion{Title: "Blade Runner", ReleaseYear: 1982, Reasoning: reasoning}

	got, err := resolve(t, []movies.SearchCandidate{candidate(78, "Blade Runner", "1982-06-25")}, s, nil)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if got.Reasoning != reasoning {
		t.Fatalf("el reasoning de Groq debe conservarse exactamente.\nesperado: %q\nfue:      %q", reasoning, got.Reasoning)
	}
}

// El título y el poster salen de TMDB, no de la Suggestion.
func TestResolver_Resolve_UsesTMDBTitle(t *testing.T) {
	got, err := resolve(t, []movies.SearchCandidate{candidate(78, "Blade Runner", "1982-06-25")},
		suggestionOf("  BLADE   runner!  ", 1982), nil)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if got.Title != "Blade Runner" {
		t.Fatalf("el título persistible debe ser el de TMDB, fue %q", got.Title)
	}
}

func TestResolver_Resolve_NilPosterIsPreserved(t *testing.T) {
	c := candidate(78, "Blade Runner", "1982-06-25") // PosterPath nil
	got, err := resolve(t, []movies.SearchCandidate{c}, suggestionOf("Blade Runner", 1982), nil)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if got.PosterPath != nil {
		t.Fatalf("sin poster en TMDB debe quedar nil, fue %q", *got.PosterPath)
	}
}

func TestResolver_Resolve_NoResults(t *testing.T) {
	for name, candidates := range map[string][]movies.SearchCandidate{
		"nil":   nil,
		"vacío": {},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := resolve(t, candidates, suggestionOf("Blade Runner", 1982), nil)
			if !errors.Is(err, ErrMovieNotResolved) {
				t.Fatalf("se esperaba ErrMovieNotResolved, fue %v", err)
			}
			if got != (Recommendation{}) {
				t.Fatalf("ante un error no debe devolverse una Recommendation: %+v", got)
			}
		})
	}
}

func TestResolver_Resolve_EmptyTitle_DoesNotCallTMDB(t *testing.T) {
	for _, title := range []string{"", "   ", "!!!"} {
		searcher := &fakeSearcher{}
		_, err := NewResolver(searcher).Resolve(context.Background(), suggestionOf(title, 1999), Exclusions{}, nil)
		if !errors.Is(err, ErrMovieNotResolved) {
			t.Errorf("título %q: se esperaba ErrMovieNotResolved, fue %v", title, err)
		}
		if len(searcher.queries) != 0 {
			t.Errorf("título %q: no debe consultarse TMDB", title)
		}
	}
}

// Mismo título, años distintos: el release_year desambigua, sin importar el
// orden en que TMDB devuelva los resultados.
func TestResolver_Resolve_SameTitleDifferentYears(t *testing.T) {
	dune1984 := candidate(841, "Dune", "1984-12-14")
	dune2021 := candidate(438631, "Dune", "2021-09-15")

	for name, order := range map[string][]movies.SearchCandidate{
		"1984 primero": {dune1984, dune2021},
		"2021 primero": {dune2021, dune1984},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := resolve(t, order, suggestionOf("Dune", 1984), nil)
			if err != nil || got.TMDBMovieID != 841 {
				t.Fatalf("Dune 1984: se esperaba ID 841, fue %+v (err %v)", got, err)
			}
			got, err = resolve(t, order, suggestionOf("Dune", 2021), nil)
			if err != nil || got.TMDBMovieID != 438631 {
				t.Fatalf("Dune 2021: se esperaba ID 438631, fue %+v (err %v)", got, err)
			}
		})
	}
}

func TestResolver_Resolve_YearTolerance(t *testing.T) {
	c := candidate(1, "The Ring", "2002-10-18")

	if got, err := resolve(t, []movies.SearchCandidate{c}, suggestionOf("The Ring", 2003), nil); err != nil || got.TMDBMovieID != 1 {
		t.Errorf("un año de diferencia debe tolerarse: %+v (err %v)", got, err)
	}
	if got, err := resolve(t, []movies.SearchCandidate{c}, suggestionOf("The Ring", 2001), nil); err != nil || got.TMDBMovieID != 1 {
		t.Errorf("un año de diferencia (hacia atrás) debe tolerarse: %+v (err %v)", got, err)
	}
	if _, err := resolve(t, []movies.SearchCandidate{c}, suggestionOf("The Ring", 2004), nil); !errors.Is(err, ErrMovieNotResolved) {
		t.Errorf("dos años de diferencia no se tolera: %v", err)
	}
}

// El candidato único a distancia 0 gana frente a uno a distancia 1.
func TestResolver_Resolve_ExactYearBeatsNeighborYear(t *testing.T) {
	exact := candidate(10, "Crash", "2004-09-10")
	neighbor := candidate(20, "Crash", "2005-01-01")

	got, err := resolve(t, []movies.SearchCandidate{neighbor, exact}, suggestionOf("Crash", 2004), nil)
	if err != nil || got.TMDBMovieID != 10 {
		t.Fatalf("debe ganar el año exacto: %+v (err %v)", got, err)
	}
}

func TestResolver_Resolve_InvalidOrMissingReleaseDate(t *testing.T) {
	for _, date := range []string{"", "1999", "1999-13-45", "no-es-fecha", "1999-10-15T00:00:00Z", "15/10/1999"} {
		t.Run(fmt.Sprintf("fecha %q", date), func(t *testing.T) {
			bad := candidate(1, "Fight Club", date)
			// Sin ningún candidato con fecha válida: no se resuelve.
			if _, err := resolve(t, []movies.SearchCandidate{bad}, suggestionOf("Fight Club", 1999), nil); !errors.Is(err, ErrMovieNotResolved) {
				t.Fatalf("un candidato sin año verificable no debe aceptarse: %v", err)
			}
			// Con otro candidato válido, gana ese aunque el inválido tenga más votos.
			good := candidate(2, "Fight Club", "1999-10-15")
			got, err := resolve(t, []movies.SearchCandidate{bad, good}, suggestionOf("Fight Club", 1999), nil)
			if err != nil || got.TMDBMovieID != 2 {
				t.Fatalf("debe elegirse el candidato con fecha válida: %+v (err %v)", got, err)
			}
		})
	}
}

// Nunca se acepta un ID de TMDB inválido, aunque título y año coincidan.
func TestResolver_Resolve_NeverAcceptsInvalidID(t *testing.T) {
	for _, id := range []int{0, -1, -603} {
		bad := candidate(id, "The Matrix", "1999-03-30")
		got, err := resolve(t, []movies.SearchCandidate{bad}, suggestionOf("The Matrix", 1999), nil)
		if !errors.Is(err, ErrMovieNotResolved) {
			t.Errorf("ID %d: se esperaba ErrMovieNotResolved, fue %v (%+v)", id, err, got)
		}
	}

	// Con un candidato válido presente, se elige ese.
	good := candidate(603, "The Matrix", "1999-03-30")
	got, err := resolve(t, []movies.SearchCandidate{candidate(0, "The Matrix", "1999-03-30"), good}, suggestionOf("The Matrix", 1999), nil)
	if err != nil || got.TMDBMovieID != 603 {
		t.Fatalf("debe elegirse el candidato con ID válido: %+v (err %v)", got, err)
	}
}

func TestResolver_Resolve_AlreadyLiked_ByID(t *testing.T) {
	c := candidate(603, "The Matrix", "1999-03-30")

	got, err := resolve(t, []movies.SearchCandidate{c}, suggestionOf("The Matrix", 1999), likeIDs(11, 603, 12))
	if !errors.Is(err, ErrAlreadyLiked) {
		t.Fatalf("se esperaba ErrAlreadyLiked, fue %v", err)
	}
	if got != (Recommendation{}) {
		t.Fatalf("no debe devolverse una Recommendation ya likeada: %+v", got)
	}
}

// La exclusión es por ID: un like guardado con otro título (localizado, mal
// escrito, lo que envió el cliente) sigue excluyendo la película.
func TestResolver_Resolve_LikeWithDifferentTitleStillExcludesByID(t *testing.T) {
	c := candidate(603, "The Matrix", "1999-03-30")
	liked := []likes.Like{{TMDBMovieID: 603, Title: "Matrix (título localizado o distinto)"}}

	if _, err := resolve(t, []movies.SearchCandidate{c}, suggestionOf("The Matrix", 1999), liked); !errors.Is(err, ErrAlreadyLiked) {
		t.Fatalf("un like con el mismo ID y otro título debe excluir: %v", err)
	}
}

// Y al revés: un like con el MISMO título pero otro ID no excluye nada. El
// título no es la garantía.
func TestResolver_Resolve_LikeWithSameTitleButDifferentIDDoesNotExclude(t *testing.T) {
	c := candidate(603, "The Matrix", "1999-03-30")
	liked := []likes.Like{{TMDBMovieID: 999999, Title: "The Matrix"}}

	got, err := resolve(t, []movies.SearchCandidate{c}, suggestionOf("The Matrix", 1999), liked)
	if err != nil || got.TMDBMovieID != 603 {
		t.Fatalf("la igualdad de títulos no debe excluir: %+v (err %v)", got, err)
	}
}

// Si el mejor candidato está likeado se rechaza la Suggestion: no se salta al
// siguiente plausible solo para satisfacer la exclusión.
func TestResolver_Resolve_LikedBestCandidate_DoesNotFallBackToNextOne(t *testing.T) {
	liked := candidate(1, "Crash", "2004-09-10")    // mejor: año exacto
	neighbor := candidate(2, "Crash", "2005-01-01") // plausible, NO likeado

	got, err := resolve(t, []movies.SearchCandidate{neighbor, liked}, suggestionOf("Crash", 2004), likeIDs(1))
	if !errors.Is(err, ErrAlreadyLiked) {
		t.Fatalf("se esperaba ErrAlreadyLiked (sin caer al vecino), fue %+v (err %v)", got, err)
	}
}

// Un like sobre una película que NO es la elegida no interfiere.
func TestResolver_Resolve_LikeOnAnotherCandidateDoesNotBlock(t *testing.T) {
	best := candidate(1, "Crash", "2004-09-10")
	neighbor := candidate(2, "Crash", "2005-01-01")

	got, err := resolve(t, []movies.SearchCandidate{best, neighbor}, suggestionOf("Crash", 2004), likeIDs(2))
	if err != nil || got.TMDBMovieID != 1 {
		t.Fatalf("un like sobre otro candidato no debe bloquear al elegido: %+v (err %v)", got, err)
	}
}

// Título original vs localizado: basta con que coincida uno de los dos, y el
// título persistible es siempre el `title` de TMDB.
func TestResolver_Resolve_OriginalVersusLocalizedTitle(t *testing.T) {
	amelie := movies.SearchCandidate{
		ID: 194, Title: "Amélie", OriginalTitle: "Le Fabuleux Destin d'Amélie Poulain", ReleaseDate: "2001-04-25",
	}

	for name, suggested := range map[string]string{
		"por título mostrado": "Amélie",
		"por título original": "Le Fabuleux Destin d'Amélie Poulain",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := resolve(t, []movies.SearchCandidate{amelie}, suggestionOf(suggested, 2001), nil)
			if err != nil || got.TMDBMovieID != 194 {
				t.Fatalf("debe resolverse por ID 194: %+v (err %v)", got, err)
			}
			if got.Title != "Amélie" {
				t.Fatalf("el título persistible es el `title` de TMDB, fue %q", got.Title)
			}
		})
	}
}

// Limitación deliberada: no hay plegado de acentos (no hay dependencia para
// ello), así que "Amelie" no equivale a "Amélie". La consecuencia es un
// ErrMovieNotResolved seguro, nunca una película equivocada.
func TestResolver_Resolve_NoAccentFolding(t *testing.T) {
	amelie := candidate(194, "Amélie", "2001-04-25")
	if _, err := resolve(t, []movies.SearchCandidate{amelie}, suggestionOf("Amelie", 2001), nil); !errors.Is(err, ErrMovieNotResolved) {
		t.Fatalf("sin plegado de acentos no debe resolverse: %v", err)
	}
}

// Un título parecido pero distinto (secuela, corto derivado) no se acepta
// aunque el año coincida: hace falta igualdad de título, no solo de año.
func TestResolver_Resolve_SimilarButDifferentTitleIsNotAccepted(t *testing.T) {
	sequel := candidate(1, "Inception: The Cobol Job", "2010-12-07")
	if _, err := resolve(t, []movies.SearchCandidate{sequel}, suggestionOf("Inception", 2010), nil); !errors.Is(err, ErrMovieNotResolved) {
		t.Fatalf("un título distinto no debe aceptarse por coincidir el año: %v", err)
	}
}

// El único candidato a distancia 0 gana frente a candidatos a distancia 1, sin
// importar cuántos sean ni el orden.
func TestResolver_Resolve_UniqueDistanceZeroBeatsNeighbors(t *testing.T) {
	exact := candidate(10, "Mother", "2009-05-28")
	early := candidate(20, "Mother", "2008-01-01")
	late := candidate(30, "Mother", "2010-01-01")

	permutations([]movies.SearchCandidate{exact, early, late}, func(order []movies.SearchCandidate) {
		got, err := resolve(t, order, suggestionOf("Mother", 2009), nil)
		if err != nil || got.TMDBMovieID != 10 {
			t.Fatalf("orden %v: debe ganar el único exacto (ID 10), fue %+v (err %v)", ids(order), got, err)
		}
	})
}

// Solo cuentan los candidatos de la menor distancia: uno único a distancia 1
// se resuelve aunque haya otros fuera de tolerancia o de otro título.
func TestResolver_Resolve_UniqueDistanceOne_IsResolved(t *testing.T) {
	neighbor := candidate(10, "Mother", "2008-05-28")
	tooFar := candidate(20, "Mother", "2005-01-01")
	otherTitle := candidate(30, "Mother Night", "2009-01-01")

	got, err := resolve(t, []movies.SearchCandidate{tooFar, otherTitle, neighbor}, suggestionOf("Mother", 2009), nil)
	if err != nil || got.TMDBMovieID != 10 {
		t.Fatalf("debe resolverse el único candidato a distancia 1: %+v (err %v)", got, err)
	}
}

// Un mismo ID repetido en los resultados no es ambigüedad.
func TestResolver_Resolve_DuplicateID_IsNotAmbiguous(t *testing.T) {
	first := candidate(10, "Mother", "2009-05-28")
	second := candidate(10, "Mother", "2009-05-28")
	poster := "/mother.jpg"
	second.PosterPath = &poster

	got, err := resolve(t, []movies.SearchCandidate{first, second}, suggestionOf("Mother", 2009), nil)
	if err != nil || got.TMDBMovieID != 10 {
		t.Fatalf("el mismo ID repetido no debe generar ambigüedad: %+v (err %v)", got, err)
	}

	// Ni siquiera junto a un vecino a distancia 1 con otro ID.
	neighbor := candidate(20, "Mother", "2010-01-01")
	got, err = resolve(t, []movies.SearchCandidate{first, neighbor, second}, suggestionOf("Mother", 2009), nil)
	if err != nil || got.TMDBMovieID != 10 {
		t.Fatalf("ID duplicado + vecino: se esperaba ID 10, fue %+v (err %v)", got, err)
	}
}

func TestResolver_Resolve_TMDBErrors_AreDistinguishable(t *testing.T) {
	temporary := fmt.Errorf("%w: status 503", movies.ErrUpstream)
	permanent := fmt.Errorf("%w: status 401: %w", movies.ErrUpstream, movies.ErrUpstreamPermanent)

	_, err := NewResolver(&fakeSearcher{err: temporary}).Resolve(context.Background(), suggestionOf("Fight Club", 1999), Exclusions{}, nil)
	if !errors.Is(err, movies.ErrUpstream) || errors.Is(err, movies.ErrUpstreamPermanent) {
		t.Errorf("error temporal: debe ser ErrUpstream y no permanente, fue %v", err)
	}
	if errors.Is(err, ErrMovieNotResolved) || errors.Is(err, ErrAlreadyLiked) {
		t.Errorf("un fallo de TMDB no es 'no resuelta' ni 'ya likeada': %v", err)
	}

	_, err = NewResolver(&fakeSearcher{err: permanent}).Resolve(context.Background(), suggestionOf("Fight Club", 1999), Exclusions{}, nil)
	if !errors.Is(err, movies.ErrUpstream) || !errors.Is(err, movies.ErrUpstreamPermanent) {
		t.Errorf("error definitivo: debe ser ErrUpstream y ErrUpstreamPermanent, fue %v", err)
	}
}

// Si el ctx del llamador terminó (shutdown), el error de TMDB no se trata
// como fallo temporal del proveedor.
func TestResolver_Resolve_CallerContextDone_PropagatesContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	searcher := &fakeSearcher{err: fmt.Errorf("%w: context canceled", movies.ErrUpstream)}

	_, err := NewResolver(searcher).Resolve(ctx, suggestionOf("Fight Club", 1999), Exclusions{}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}
	if errors.Is(err, movies.ErrUpstream) {
		t.Fatal("la cancelación del llamador no debe reportarse como fallo de TMDB")
	}
}

func TestNormalizeTitle(t *testing.T) {
	cases := map[string]string{
		"The Matrix":                        "the matrix",
		"  THE   MATRIX  ":                  "the matrix",
		"Spider-Man: Into the Spider-Verse": "spider man into the spider verse",
		"Ocean's Eleven":                    "ocean s eleven",
		"Amélie":                            "amélie",
		"1917":                              "1917",
		"!!!":                               "",
		"":                                  "",
		"WALL·E":                            "wall e",
	}
	for in, want := range cases {
		if got := normalizeTitle(in); got != want {
			t.Errorf("normalizeTitle(%q) = %q, esperado %q", in, got, want)
		}
	}
}

func ids(cs []movies.SearchCandidate) []int {
	result := make([]int, 0, len(cs))
	for _, c := range cs {
		result = append(result, c.ID)
	}
	return result
}

// permutations invoca fn con cada permutación de items (sin modificar items).
func permutations(items []movies.SearchCandidate, fn func([]movies.SearchCandidate)) {
	var rec func(k int, cur []movies.SearchCandidate)
	rec = func(k int, cur []movies.SearchCandidate) {
		if k == len(cur) {
			fn(slices.Clone(cur))
			return
		}
		for i := k; i < len(cur); i++ {
			cur[k], cur[i] = cur[i], cur[k]
			rec(k+1, cur)
			cur[k], cur[i] = cur[i], cur[k]
		}
	}
	rec(0, slices.Clone(items))
}

// ---- géneros a evitar ----

const (
	genreAction = 28
	genreHorror = 27
	genreSciFi  = 878
	genreDrama  = 18
)

func resolveWithAvoided(t *testing.T, candidates []movies.SearchCandidate, liked []likes.Like, avoided ...int) (Recommendation, error, *fakeSearcher) {
	t.Helper()
	searcher := &fakeSearcher{candidates: candidates}
	rec, err := NewResolver(searcher).Resolve(context.Background(), Suggestion{Title: "Alien", ReleaseYear: 1979, Reasoning: "motivo"}, exclusionsOf(liked), avoided)
	return rec, err, searcher
}

func TestResolver_AvoidedGenre_PermittedMovieIsAccepted(t *testing.T) {
	cands := []movies.SearchCandidate{candidateWithGenres(348, "Alien", "1979-05-25", genreSciFi, genreHorror)}

	rec, err, _ := resolveWithAvoided(t, cands, nil, genreDrama, genreAction)

	if err != nil || rec.TMDBMovieID != 348 {
		t.Fatalf("sin géneros en común debe aceptarse: %+v, %v", rec, err)
	}
}

func TestResolver_AvoidedGenre_MovieWithAnAvoidedGenreIsRejected(t *testing.T) {
	cands := []movies.SearchCandidate{candidateWithGenres(348, "Alien", "1979-05-25", genreSciFi, genreHorror)}

	rec, err, _ := resolveWithAvoided(t, cands, nil, genreHorror)

	if !errors.Is(err, ErrAvoidedGenre) || rec != (Recommendation{}) {
		t.Fatalf("se esperaba ErrAvoidedGenre sin recomendación, fue %+v, %v", rec, err)
	}
}

func TestResolver_AvoidedGenre_AnySingleMatchAmongSeveralRejects(t *testing.T) {
	cands := []movies.SearchCandidate{candidateWithGenres(348, "Alien", "1979-05-25", genreDrama, genreSciFi, genreHorror)}

	_, err, _ := resolveWithAvoided(t, cands, nil, genreAction, genreHorror, 99)

	if !errors.Is(err, ErrAvoidedGenre) {
		t.Fatalf("un solo género en común alcanza para rechazar: %v", err)
	}
}

func TestResolver_AvoidedGenre_NoAvoidedGenresMeansNoRestriction(t *testing.T) {
	cands := []movies.SearchCandidate{candidateWithGenres(348, "Alien", "1979-05-25", genreHorror)}

	for name, avoided := range map[string][]int{"nil": nil, "vacía": {}} {
		if _, err, _ := resolveWithAvoided(t, cands, nil, avoided...); err != nil {
			t.Errorf("%s: sin géneros a evitar no debe rechazarse: %v", name, err)
		}
	}
}

// El género se evalúa sobre la película ya elegida, no sobre otros candidatos de
// la búsqueda: un homónimo de otro año con un género a evitar no la descarta.
func TestResolver_AvoidedGenre_OnlyTheResolvedCandidateCounts(t *testing.T) {
	cands := []movies.SearchCandidate{
		candidateWithGenres(348, "Alien", "1979-05-25", genreSciFi),
		candidateWithGenres(999, "Alien", "2012-01-01", genreHorror), // fuera de tolerancia de año
	}

	rec, err, _ := resolveWithAvoided(t, cands, nil, genreHorror)

	if err != nil || rec.TMDBMovieID != 348 {
		t.Fatalf("debe evaluarse solo la película resuelta: %+v, %v", rec, err)
	}
}

func TestResolver_AvoidedGenre_DoesNotCallTMDBAgain(t *testing.T) {
	cands := []movies.SearchCandidate{candidateWithGenres(348, "Alien", "1979-05-25", genreHorror)}

	_, _, searcher := resolveWithAvoided(t, cands, nil, genreHorror)

	if len(searcher.queries) != 1 {
		t.Fatalf("la validación usa los metadatos de la búsqueda: se esperaba 1 consulta, hubo %d", len(searcher.queries))
	}
}

func TestResolver_AvoidedGenre_AlreadyLikedIsReportedFirst(t *testing.T) {
	cands := []movies.SearchCandidate{candidateWithGenres(348, "Alien", "1979-05-25", genreHorror)}

	_, err, _ := resolveWithAvoided(t, cands, likeIDs(348), genreHorror)

	if !errors.Is(err, ErrAlreadyLiked) {
		t.Fatalf("se esperaba ErrAlreadyLiked antes que el género: %v", err)
	}
}

func TestClassifyAttemptError_AvoidedGenreIsARetryableUnusableSuggestion(t *testing.T) {
	failure := classifyAttemptError(fmt.Errorf("resolviendo: %w", ErrAvoidedGenre))

	if !failure.retryable || failure.category != categoryAvoidedGenre || failure.noLikes {
		t.Fatalf("clasificación inesperada: %+v", failure)
	}
}
