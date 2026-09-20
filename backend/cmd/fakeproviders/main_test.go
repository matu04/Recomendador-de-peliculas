package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func chat(t *testing.T, s *server, system, user string) (int, string) {
	t.Helper()
	body := `{"messages":[{"role":"system","content":` + jsonString(system) + `},{"role":"user","content":` + jsonString(user) + `}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer fake")
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func jsonString(s string) string {
	replaced := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s)
	return `"` + replaced + `"`
}

func TestChat_SuggestsAFilmThatIsNotAmongTheFavorites(t *testing.T) {
	user := "1. \"Blade Runner 2049\"\n2. \"Arrival\"\n"

	code, body := chat(t, newServer(), "explica en español", user)

	if code != http.StatusOK || strings.Contains(body, `Blade Runner 2049\",\"release`) || !strings.Contains(body, "Ex Machina") {
		t.Fatalf("debe saltar las favoritas y sugerir la siguiente: %d %s", code, body)
	}
}

func TestChat_TransientFailuresHappenOnlyTheFirstTime(t *testing.T) {
	s := newServer()
	user := "1. \"Heat\"\nNota: #500"

	first, _ := chat(t, s, "", user)
	second, _ := chat(t, s, "", user)

	if first != http.StatusServiceUnavailable || second != http.StatusOK {
		t.Fatalf("esperado 503 y luego 200, fue %d y %d", first, second)
	}
}

func TestChat_ReasoningEchoesMoodAndLanguage(t *testing.T) {
	_, body := chat(t, newServer(), "explica en inglés", "1. \"Heat\"\nÁnimo buscado ahora: tensa y de suspenso\n")

	if !strings.Contains(body, "matches your taste (tensa y de suspenso)") {
		t.Fatalf("la explicación debe reflejar el ánimo y el idioma: %s", body)
	}
}

func TestTMDB_RequiresAuthorizationHeader(t *testing.T) {
	rec := httptest.NewRecorder()

	newServer().routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/3/movie/popular", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sin Authorization se esperaba 401, fue %d", rec.Code)
	}
}

func TestChat_TwinsAndNoGenreBehaviors(t *testing.T) {
	_, twins := chat(t, newServer(), "", "1. \"Heat\"\nNota: #twins")
	if !strings.Contains(twins, "Gemelas") {
		t.Fatalf("#twins sugiere la película con dos fichas homónimas: %s", twins)
	}
	_, first := chat(t, newServer(), "", "1. \"Heat\"\nNota: #nogenre")
	if !strings.Contains(first, "Sin Género") {
		t.Fatalf("#nogenre sugiere la película sin géneros: %s", first)
	}
	_, retry := chat(t, newServer(), "", "1. \"Heat\"\nPelículas ya descartadas: \"Sin Género\"\nNota: #nogenre")
	if strings.Contains(retry, "Sin Género") {
		t.Fatalf("una vez descartada no se repite: %s", retry)
	}
}

func TestChat_StubbornIgnoresTheListsInThePrompt(t *testing.T) {
	prompt := "Películas que ya vio (no las recomiendes): \"Blade Runner 2049\"\nNota: #stubborn"
	for i := 0; i < 3; i++ {
		if _, got := chat(t, newServer(), "", prompt); !strings.Contains(got, "Blade Runner 2049") {
			t.Fatalf("#stubborn repite siempre la misma película: %s", got)
		}
	}
}

func TestSearch_ReportsVoteCountAndEmptyGenresForTheGenreLessFilm(t *testing.T) {
	s := newServer()
	req := httptest.NewRequest(http.MethodGet, "/3/search/movie?query=gemelas", nil)
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if strings.Count(rec.Body.String(), `"title":"Gemelas"`) != 2 || !strings.Contains(rec.Body.String(), `"vote_count":30`) {
		t.Fatalf("debe haber dos fichas homónimas con vote_count: %s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/3/search/movie?query=sin+g%C3%A9nero", nil)
	req.Header.Set("Authorization", "Bearer x")
	rec = httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"genre_ids":[]`) {
		t.Fatalf("la película sin géneros informa genre_ids vacío: %s", rec.Body.String())
	}
}

func TestStats_CountsCallsPerEndpoint(t *testing.T) {
	s := newServer()
	for _, path := range []string{"/3/genre/movie/list?language=es", "/3/genre/movie/list?language=es", "/3/search/movie?query=x"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer x")
		s.routes().ServeHTTP(httptest.NewRecorder(), req)
	}
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/stats", nil))

	if !strings.Contains(rec.Body.String(), `"genres_es":2`) || !strings.Contains(rec.Body.String(), `"search":1`) {
		t.Fatalf("contadores inesperados: %s", rec.Body.String())
	}
}
