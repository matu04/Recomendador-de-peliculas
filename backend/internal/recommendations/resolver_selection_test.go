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

// recordingPicker es la fuente de azar controlada de los tests: registra cuántos
// candidatos se le ofrecieron y devuelve siempre el índice configurado.
type recordingPicker struct {
	index int
	calls []int
}

func (p *recordingPicker) pick(n int) int {
	p.calls = append(p.calls, n)
	return p.index
}

// cand arma un candidato completo (con votos y géneros).
func cand(id int, title, releaseDate string, votes int, genres ...int) movies.SearchCandidate {
	c := candidate(id, title, releaseDate)
	c.VoteCount = votes
	c.GenreIDs = genres
	return c
}

func resolveWith(t *testing.T, picker *recordingPicker, candidates []movies.SearchCandidate, s Suggestion, liked []likes.Like, avoided ...int) (Recommendation, error, *fakeSearcher) {
	t.Helper()
	searcher := &fakeSearcher{candidates: candidates}
	rec, err := newResolver(searcher, picker.pick).Resolve(t.Context(), s, exclusionsOf(liked), avoided)
	return rec, err, searcher
}

const (
	gAction = 28
	gHorror = 27
	gDrama  = 18
)

// ---- identificación inequívoca ----

func TestSelection_UnequivocalTitleAndYear_NeverDrawsLots(t *testing.T) {
	picker := &recordingPicker{}
	cands := []movies.SearchCandidate{cand(78, "Blade Runner", "1982-06-25", 9000, gDrama), cand(335984, "Blade Runner 2049", "2017-10-04", 8000)}

	rec, err, _ := resolveWith(t, picker, cands, suggestionOf("Blade Runner", 1982), nil)

	if err != nil || rec.TMDBMovieID != 78 || len(picker.calls) != 0 {
		t.Fatalf("debe resolverse sin sorteo: %+v, %v, sorteos=%v", rec, err, picker.calls)
	}
}

func TestSelection_SameTitleDifferentYears_YearDecides(t *testing.T) {
	cands := []movies.SearchCandidate{
		cand(1, "Dune", "1984-12-14", 5000),
		cand(2, "Dune", "2021-09-15", 9000),
		cand(3, "Dune", "2000-12-03", 700),
	}
	for year, want := range map[int]int{1984: 1, 2021: 2, 2000: 3} {
		picker := &recordingPicker{}
		rec, err, _ := resolveWith(t, picker, cands, suggestionOf("Dune", year), nil)
		if err != nil || rec.TMDBMovieID != want || len(picker.calls) != 0 {
			t.Errorf("año %d: se esperaba el ID %d sin sorteo, fue %+v (%v, sorteos %v)", year, want, rec, err, picker.calls)
		}
	}
}

func TestSelection_Remakes_YearIdentifiesEachVersion(t *testing.T) {
	cands := []movies.SearchCandidate{cand(539, "Psycho", "1960-06-16", 9000), cand(10011, "Psycho", "1998-12-04", 2000)}
	cases := []struct{ year, want int }{{1960, 539}, {1998, 10011}, {1999, 10011}, {1961, 539}}

	for _, c := range cases {
		picker := &recordingPicker{}
		rec, err, _ := resolveWith(t, picker, cands, suggestionOf("Psycho", c.year), nil)
		if err != nil || rec.TMDBMovieID != c.want || len(picker.calls) != 0 {
			t.Errorf("año %d: se esperaba %d sin sorteo, fue %+v (%v)", c.year, c.want, rec, err)
		}
	}
}

// ---- exacta vs aproximada: nunca se sortea entre niveles distintos ----

func TestSelection_ExactYearBeatsNeighbor_EvenWithFarMoreVotes(t *testing.T) {
	picker := &recordingPicker{}
	exact := cand(1, "Crash", "2004-09-10", 3)
	neighbor := cand(2, "Crash", "2005-01-01", 1_000_000)

	permutations([]movies.SearchCandidate{exact, neighbor}, func(order []movies.SearchCandidate) {
		rec, err, _ := resolveWith(t, picker, order, suggestionOf("Crash", 2004), nil)
		if err != nil || rec.TMDBMovieID != 1 {
			t.Fatalf("orden %v: el año exacto gana aunque el vecino tenga muchos votos: %+v (%v)", ids(order), rec, err)
		}
	})
	if len(picker.calls) != 0 {
		t.Fatalf("no debe sortearse entre años distintos: %v", picker.calls)
	}
}

func TestSelection_TitleMatchBeatsOriginalTitleOnlyMatch(t *testing.T) {
	picker := &recordingPicker{}
	byTitle := movies.SearchCandidate{ID: 20, Title: "Mother", OriginalTitle: "Madeo", ReleaseDate: "2009-05-28", VoteCount: 10}
	byOriginal := movies.SearchCandidate{ID: 10, Title: "Madre", OriginalTitle: "Mother", ReleaseDate: "2009-05-28", VoteCount: 90000}

	rec, err, _ := resolveWith(t, picker, []movies.SearchCandidate{byOriginal, byTitle}, suggestionOf("Mother", 2009), nil)

	if err != nil || rec.TMDBMovieID != 20 || len(picker.calls) != 0 {
		t.Fatalf("la coincidencia con `title` gana a la de `original_title`: %+v (%v, sorteos %v)", rec, err, picker.calls)
	}
}

func TestSelection_IdenticalTextBeatsMerelyNormalizedText(t *testing.T) {
	picker := &recordingPicker{}
	exactText := cand(2, "Spider-Man", "2002-05-03", 10)
	normalizedOnly := cand(1, "Spider Man", "2002-05-03", 50000)

	rec, err, _ := resolveWith(t, picker, []movies.SearchCandidate{normalizedOnly, exactText}, suggestionOf("Spider-Man", 2002), nil)

	if err != nil || rec.TMDBMovieID != 2 || len(picker.calls) != 0 {
		t.Fatalf("el texto idéntico gana al solo normalizado: %+v (%v, sorteos %v)", rec, err, picker.calls)
	}
}

// ---- indistinguibles: último recurso ----

func TestSelection_IndistinguishableCandidates_AreDrawnAmongExactlyThose(t *testing.T) {
	a := cand(30, "Mother", "2009-05-28", 10)
	b := cand(20, "Mother", "2009-06-01", 12)

	for index, want := range map[int]int{0: 20, 1: 30} { // orden estable por ID
		picker := &recordingPicker{index: index}
		permutations([]movies.SearchCandidate{a, b}, func(order []movies.SearchCandidate) {
			rec, err, searcher := resolveWith(t, picker, order, suggestionOf("Mother", 2009), nil)
			if err != nil || rec.TMDBMovieID != want {
				t.Fatalf("índice %d, orden %v: se esperaba el ID %d, fue %+v (%v)", index, ids(order), want, rec, err)
			}
			if len(searcher.queries) != 1 {
				t.Fatalf("el sorteo no debe hacer llamadas a TMDB: %d consultas", len(searcher.queries))
			}
		})
		for _, n := range picker.calls {
			if n != 2 {
				t.Fatalf("el sorteo debe ofrecer exactamente los 2 candidatos válidos, ofreció %d", n)
			}
		}
	}
}

func TestSelection_IndistinguishableAtDistanceOne_AreDrawn(t *testing.T) {
	picker := &recordingPicker{index: 1}
	before := cand(1, "Mother", "2009-05-28", 5)
	after := cand(2, "Mother", "2011-05-28", 5)

	rec, err, _ := resolveWith(t, picker, []movies.SearchCandidate{before, after}, suggestionOf("Mother", 2010), nil)

	if err != nil || rec.TMDBMovieID != 2 || len(picker.calls) != 1 || picker.calls[0] != 2 {
		t.Fatalf("a la misma distancia el año no distingue: se sortea entre ambos: %+v (%v, %v)", rec, err, picker.calls)
	}
}

func TestSelection_OutOfRangeIndexFromThePickerIsContained(t *testing.T) {
	cands := []movies.SearchCandidate{cand(1, "Mother", "2009-01-01", 5), cand(2, "Mother", "2009-02-01", 5), cand(3, "Mother", "2009-03-01", 5)}
	for _, index := range []int{-1, 3, 99} {
		picker := &recordingPicker{index: index}
		rec, err, _ := resolveWith(t, picker, cands, suggestionOf("Mother", 2009), nil)
		if err != nil || rec.TMDBMovieID < 1 || rec.TMDBMovieID > 3 {
			t.Errorf("índice %d: debe caer dentro de los candidatos: %+v (%v)", index, rec, err)
		}
	}
}

func TestSelection_DefaultRandomSource_PicksAmongTheValidCandidates(t *testing.T) {
	cands := []movies.SearchCandidate{cand(1, "Mother", "2009-01-01", 5), cand(2, "Mother", "2009-02-01", 5)}
	seen := map[int]bool{}
	for i := 0; i < 60; i++ {
		rec, err := NewResolver(&fakeSearcher{candidates: cands}).Resolve(t.Context(), suggestionOf("Mother", 2009), Exclusions{}, nil)
		if err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
		seen[rec.TMDBMovieID] = true
	}
	if !seen[1] || !seen[2] || len(seen) != 2 {
		t.Fatalf("con la fuente real deben aparecer ambos y solo ellos: %v", seen)
	}
}

// ---- votos: el desempate anterior al sorteo ----

func TestSelection_ClearVoteDominanceDecidesWithoutDrawing(t *testing.T) {
	picker := &recordingPicker{}
	famous := cand(2, "Moon", "2009-06-12", 9000)
	obscure := cand(1, "Moon", "2009-01-01", 40)

	rec, err, _ := resolveWith(t, picker, []movies.SearchCandidate{obscure, famous}, suggestionOf("Moon", 2009), nil)

	if err != nil || rec.TMDBMovieID != 2 || len(picker.calls) != 0 {
		t.Fatalf("la película con muchísimos más votos gana sin sorteo: %+v (%v, %v)", rec, err, picker.calls)
	}
}

func TestSelection_WeakVoteAdvantageIsNotADecisiveTiebreaker(t *testing.T) {
	cases := map[string][2]int{
		"votos parecidos":           {900, 700},
		"ventaja menor a 10 veces":  {900, 100},
		"pocos votos en total":      {99, 1},
		"ambos sin votos":           {0, 0},
		"el líder no llega al piso": {80, 2},
	}
	for name, votes := range cases {
		picker := &recordingPicker{}
		cands := []movies.SearchCandidate{cand(1, "Moon", "2009-01-01", votes[0]), cand(2, "Moon", "2009-02-01", votes[1])}
		_, err, _ := resolveWith(t, picker, cands, suggestionOf("Moon", 2009), nil)
		if err != nil || len(picker.calls) != 1 {
			t.Errorf("%s: sin dominancia clara debe sortearse una vez: %v (%v)", name, err, picker.calls)
		}
	}
}

// ---- favoritas ----

func TestSelection_LikedCandidateIsExcluded_TheOtherOneIsReturnedWithoutDrawing(t *testing.T) {
	picker := &recordingPicker{}
	cands := []movies.SearchCandidate{cand(1, "Mother", "2009-01-01", 5), cand(2, "Mother", "2009-02-01", 5)}

	rec, err, _ := resolveWith(t, picker, cands, suggestionOf("Mother", 2009), likeIDs(1))

	if err != nil || rec.TMDBMovieID != 2 || len(picker.calls) != 0 {
		t.Fatalf("queda un único candidato válido: se devuelve sin sorteo: %+v (%v, %v)", rec, err, picker.calls)
	}
}

func TestSelection_LikedCandidatesNeverTakePartInTheDraw(t *testing.T) {
	cands := []movies.SearchCandidate{cand(1, "Mother", "2009-01-01", 5), cand(2, "Mother", "2009-02-01", 5), cand(3, "Mother", "2009-03-01", 5), cand(4, "Mother", "2009-04-01", 5)}

	for index := 0; index < 4; index++ {
		picker := &recordingPicker{index: index}
		rec, err, _ := resolveWith(t, picker, cands, suggestionOf("Mother", 2009), likeIDs(2, 4))
		if err != nil || rec.TMDBMovieID == 2 || rec.TMDBMovieID == 4 {
			t.Fatalf("índice %d: una favorita no puede salir del sorteo: %+v (%v)", index, rec, err)
		}
		if len(picker.calls) != 1 || picker.calls[0] != 2 {
			t.Fatalf("el sorteo solo ve los 2 candidatos válidos, vio %v", picker.calls)
		}
	}
}

func TestSelection_AllBestTierLiked_IsRejectedWithoutFallingToAWorseTier(t *testing.T) {
	picker := &recordingPicker{}
	cands := []movies.SearchCandidate{cand(1, "Crash", "2004-09-10", 5), cand(2, "Crash", "2005-01-01", 5000)}

	rec, err, _ := resolveWith(t, picker, cands, suggestionOf("Crash", 2004), likeIDs(1))

	if !errors.Is(err, ErrAlreadyLiked) || rec != (Recommendation{}) || len(picker.calls) != 0 {
		t.Fatalf("si la película identificada es favorita no se entrega otra distinta: %+v (%v)", rec, err)
	}
}

// ---- géneros a evitar ----

func TestSelection_AvoidedGenreCandidatesNeverTakePartInTheDraw(t *testing.T) {
	cands := []movies.SearchCandidate{
		cand(1, "Mother", "2009-01-01", 5, gHorror),
		cand(2, "Mother", "2009-02-01", 5, gDrama),
		cand(3, "Mother", "2009-03-01", 5, gAction, gHorror),
		cand(4, "Mother", "2009-04-01", 5, gAction),
	}
	for index := 0; index < 2; index++ {
		picker := &recordingPicker{index: index}
		rec, err, _ := resolveWith(t, picker, cands, suggestionOf("Mother", 2009), nil, gHorror)
		if err != nil || rec.TMDBMovieID == 1 || rec.TMDBMovieID == 3 {
			t.Fatalf("índice %d: un candidato con género a evitar no puede salir del sorteo: %+v (%v)", index, rec, err)
		}
		if len(picker.calls) != 1 || picker.calls[0] != 2 {
			t.Fatalf("el sorteo solo ve los 2 válidos, vio %v", picker.calls)
		}
	}
}

func TestSelection_AvoidedGenre_PermittedMovieIsAccepted_ForbiddenIsDiscarded(t *testing.T) {
	picker := &recordingPicker{}
	allowed := []movies.SearchCandidate{cand(1, "Alien", "1979-05-25", 9000, gAction, gDrama)}
	forbidden := []movies.SearchCandidate{cand(1, "Alien", "1979-05-25", 9000, gAction, gHorror)}

	if rec, err, _ := resolveWith(t, picker, allowed, suggestionOf("Alien", 1979), nil, gHorror); err != nil || rec.TMDBMovieID != 1 {
		t.Fatalf("sin géneros en común debe aceptarse: %+v (%v)", rec, err)
	}
	if _, err, _ := resolveWith(t, picker, forbidden, suggestionOf("Alien", 1979), nil, gHorror); !errors.Is(err, ErrAvoidedGenre) {
		t.Fatalf("con un género a evitar debe descartarse: %v", err)
	}
}

func TestSelection_MissingGenreMetadata_DependsOnWhetherTheUserAvoidsGenres(t *testing.T) {
	picker := &recordingPicker{}
	noMetadata := []movies.SearchCandidate{cand(1, "Alien", "1979-05-25", 9000)} // sin genre_ids

	// 1. Sin géneros a evitar, la falta de metadatos no bloquea.
	for name, avoided := range map[string][]int{"nil": nil, "vacía": {}} {
		if rec, err, _ := resolveWith(t, picker, noMetadata, suggestionOf("Alien", 1979), nil, avoided...); err != nil || rec.TMDBMovieID != 1 {
			t.Errorf("%s: sin restricciones debe aceptarse: %+v (%v)", name, rec, err)
		}
	}
	// 2. Con géneros a evitar y sin metadatos, no se acepta automáticamente.
	rec, err, _ := resolveWith(t, picker, noMetadata, suggestionOf("Alien", 1979), nil, gHorror)
	if !errors.Is(err, ErrGenresUnverifiable) || rec != (Recommendation{}) {
		t.Fatalf("no verificable con restricciones: debe rechazarse: %+v (%v)", rec, err)
	}
}

func TestSelection_UnverifiableCandidateIsExcludedButAVerifiedOneStillWins(t *testing.T) {
	picker := &recordingPicker{}
	cands := []movies.SearchCandidate{cand(1, "Mother", "2009-01-01", 5), cand(2, "Mother", "2009-02-01", 5, gDrama)}

	rec, err, _ := resolveWith(t, picker, cands, suggestionOf("Mother", 2009), nil, gHorror)

	if err != nil || rec.TMDBMovieID != 2 || len(picker.calls) != 0 {
		t.Fatalf("el verificado y permitido gana sin sorteo: %+v (%v, %v)", rec, err, picker.calls)
	}
}

func TestSelection_MissingMetadataWithoutRestrictions_CanTakePartInTheDraw(t *testing.T) {
	picker := &recordingPicker{index: 0}
	cands := []movies.SearchCandidate{cand(1, "Mother", "2009-01-01", 5), cand(2, "Mother", "2009-02-01", 5, gDrama)}

	_, err, _ := resolveWith(t, picker, cands, suggestionOf("Mother", 2009), nil)

	if err != nil || len(picker.calls) != 1 || picker.calls[0] != 2 {
		t.Fatalf("sin restricciones ambos son válidos: %v (%v)", err, picker.calls)
	}
}

func TestSelection_AllBestTierAvoided_IsRejectedWithoutFallingToAWorseTier(t *testing.T) {
	picker := &recordingPicker{}
	cands := []movies.SearchCandidate{cand(1, "Crash", "2004-09-10", 5, gHorror), cand(2, "Crash", "2005-01-01", 5000, gDrama)}

	_, err, _ := resolveWith(t, picker, cands, suggestionOf("Crash", 2004), nil, gHorror)

	if !errors.Is(err, ErrAvoidedGenre) {
		t.Fatalf("la película identificada incumple la restricción: no se entrega el vecino: %v", err)
	}
}

func TestSelection_ExclusionPriority_LikedThenAvoidedThenUnverifiable(t *testing.T) {
	picker := &recordingPicker{}
	liked := cand(1, "Mother", "2009-01-01", 5, gDrama)
	avoided := cand(2, "Mother", "2009-02-01", 5, gHorror)
	unknown := cand(3, "Mother", "2009-03-01", 5)

	cases := []struct {
		cands []movies.SearchCandidate
		likes []likes.Like
		want  error
	}{
		{[]movies.SearchCandidate{liked, avoided, unknown}, likeIDs(1), ErrAlreadyLiked},
		{[]movies.SearchCandidate{avoided, unknown}, nil, ErrAvoidedGenre},
		{[]movies.SearchCandidate{unknown}, nil, ErrGenresUnverifiable},
	}
	for i, c := range cases {
		if _, err, _ := resolveWith(t, picker, c.cands, suggestionOf("Mother", 2009), c.likes, gHorror); !errors.Is(err, c.want) {
			t.Errorf("caso %d: se esperaba %v, fue %v", i, c.want, err)
		}
	}
}

// ---- ausencia de candidatos válidos ----

func TestSelection_NoIdentifiedCandidate_IsNotResolved_AndNeverDraws(t *testing.T) {
	cases := map[string][]movies.SearchCandidate{
		"sin resultados":         nil,
		"otro título":            {cand(1, "Mother Night", "2009-01-01", 100)},
		"año fuera de rango":     {cand(1, "Mother", "2001-01-01", 100)},
		"sin fecha":              {cand(1, "Mother", "", 100)},
		"ID inválido":            {cand(0, "Mother", "2009-01-01", 100)},
		"solo candidatos ajenos": {cand(1, "Mother Night", "2009-01-01", 5), cand(2, "Mother", "1990-01-01", 5)},
	}
	for name, cands := range cases {
		picker := &recordingPicker{}
		rec, err, searcher := resolveWith(t, picker, cands, suggestionOf("Mother", 2009), nil)
		if !errors.Is(err, ErrMovieNotResolved) || rec != (Recommendation{}) || len(picker.calls) != 0 || len(searcher.queries) != 1 {
			t.Errorf("%s: se esperaba ErrMovieNotResolved sin sorteo y con 1 consulta: %v, sorteos=%v, consultas=%d", name, err, picker.calls, len(searcher.queries))
		}
	}
}

// El resultado no depende del orden en que TMDB devuelve los candidatos.
func TestSelection_OutcomeIsIndependentOfTMDBOrder(t *testing.T) {
	cands := []movies.SearchCandidate{cand(3, "Mother", "2009-03-01", 5), cand(1, "Mother", "2009-01-01", 5), cand(2, "Mother", "2009-02-01", 5)}
	var results []int
	permutations(cands, func(order []movies.SearchCandidate) {
		picker := &recordingPicker{index: 1}
		rec, _, _ := resolveWith(t, picker, order, suggestionOf("Mother", 2009), nil)
		results = append(results, rec.TMDBMovieID)
	})
	if !slices.Equal(results, slices.Repeat([]int{2}, len(results))) {
		t.Fatalf("con el mismo índice el elegido debe ser siempre el mismo (ID 2): %v", results)
	}
}

// ---- límite de intentos, con el resolver real dentro del procesador ----

func TestSelection_ProcessorWithTheRealResolver_NeverExceedsTheAttemptLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		cands   []movies.SearchCandidate
		avoided []int
	}{
		"todo descartado por género":        {[]movies.SearchCandidate{cand(1, "Blade Runner", "1982-06-25", 5, gHorror), cand(2, "Blade Runner", "1982-07-01", 5, gHorror)}, []int{gHorror}},
		"ninguna coincide con TMDB":         {nil, nil},
		"géneros no verificables":           {[]movies.SearchCandidate{cand(1, "Blade Runner", "1982-06-25", 5)}, []int{gHorror}},
		"todas las coincidencias favoritas": {[]movies.SearchCandidate{cand(603, "Blade Runner", "1982-06-25", 5)}, nil},
	} {
		h := newHarness(t)
		h.groq.steps = []suggestStep{{suggestion: Suggestion{Title: "Blade Runner", ReleaseYear: 1982, Reasoning: "x"}}}
		h.prefs.found = true
		h.prefs.prefs.AvoidedGenreIDs = tc.avoided
		h.genres.genres = []movies.Genre{{ID: gHorror, Name: "Horror"}}
		searcher := &fakeSearcher{candidates: tc.cands}
		picker := &recordingPicker{}
		h.p.resolver = newResolver(searcher, picker.pick)

		if err := h.run(); err != nil {
			t.Fatalf("%s: error inesperado: %v", name, err)
		}

		if h.repo.req.Status != StatusFailed {
			t.Errorf("%s: sin película válida debe terminar FAILED, fue %v", name, h.repo.req.Status)
		}
		if h.groq.calls != DefaultMaxAttempts || len(searcher.queries) != DefaultMaxAttempts {
			t.Errorf("%s: los intentos no deben superar %d: modelo=%d, consultas TMDB=%d", name, DefaultMaxAttempts, h.groq.calls, len(searcher.queries))
		}
		if len(picker.calls) != 0 {
			t.Errorf("%s: sin candidatos válidos no debe haber sorteo: %v", name, picker.calls)
		}
	}
}

func TestSelection_ProcessorWithTheRealResolver_RejectedTitleIsNotRepeated(t *testing.T) {
	h := newHarness(t)
	h.groq.steps = []suggestStep{
		{suggestion: Suggestion{Title: "Alien", ReleaseYear: 1979, Reasoning: "a"}},
		{suggestion: Suggestion{Title: "Heat", ReleaseYear: 1995, Reasoning: "b"}},
	}
	h.prefs.found = true
	h.prefs.prefs.AvoidedGenreIDs = []int{gHorror}
	h.genres.genres = []movies.Genre{{ID: gHorror, Name: "Horror"}}
	h.p.resolver = newResolver(&searcherByTitle{
		"Alien": {cand(348, "Alien", "1979-05-25", 9000, gHorror)},
		"Heat":  {cand(949, "Heat", "1995-12-15", 9000, gAction)},
	}, (&recordingPicker{}).pick)

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if h.repo.req.Status != StatusCompleted || h.groq.calls != 2 {
		t.Fatalf("esperado COMPLETED en el segundo intento: %v con %d llamadas", h.repo.req.Status, h.groq.calls)
	}
	if got := h.groq.inputs[1].Rejected; len(got) != 1 || got[0] != "Alien" {
		t.Fatalf("el segundo intento debe pedir no repetir la descartada: %v", got)
	}
}

// searcherByTitle devuelve candidatos distintos según lo que se busca.
type searcherByTitle map[string][]movies.SearchCandidate

func (s searcherByTitle) SearchCandidates(_ context.Context, query string) ([]movies.SearchCandidate, error) {
	if cands, ok := s[query]; ok {
		return cands, nil
	}
	return nil, fmt.Errorf("consulta inesperada %q", query)
}
