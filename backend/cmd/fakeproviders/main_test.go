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
