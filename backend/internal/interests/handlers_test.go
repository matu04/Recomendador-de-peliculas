package interests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/auth"
)

type fakeService struct {
	err      error
	gotUser  uuid.UUID
	gotID    int
	gotTitle string
	removed  int
	list     []Interest
}

func (f *fakeService) Add(ctx context.Context, userID uuid.UUID, id int, title string, poster *string) (Interest, error) {
	f.gotUser, f.gotID, f.gotTitle = userID, id, title
	return Interest{TMDBMovieID: id, Title: title, PosterPath: poster, CreatedAt: time.Unix(0, 0)}, f.err
}

func (f *fakeService) Remove(ctx context.Context, userID uuid.UUID, id int) error {
	f.gotUser, f.gotID = userID, id
	f.removed++
	return f.err
}

func (f *fakeService) List(ctx context.Context, userID uuid.UUID) ([]Interest, error) {
	f.gotUser = userID
	return f.list, f.err
}

var testSecret = []byte("interests-test-secret")

// newMux registra las mismas rutas que cmd/api/main.go, detrás de RequireAuth.
func newMux(svc interestsService) *http.ServeMux {
	requireAuth := auth.RequireAuth(testSecret)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/interests", requireAuth(ListHandler(svc)))
	mux.Handle("PUT /api/v1/interests/{tmdb_movie_id}", requireAuth(AddHandler(svc)))
	mux.Handle("DELETE /api/v1/interests/{tmdb_movie_id}", requireAuth(RemoveHandler(svc)))
	return mux
}

func do(mux *http.ServeMux, method, path, body string, user uuid.UUID) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != uuid.Nil {
		token, _, err := auth.GenerateToken(user, testSecret, time.Hour)
		if err != nil {
			panic(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestHandlers_RequireAuthentication(t *testing.T) {
	mux := newMux(&fakeService{})
	for _, c := range [][2]string{{"GET", "/api/v1/interests"}, {"PUT", "/api/v1/interests/603"}, {"DELETE", "/api/v1/interests/603"}} {
		if rec := do(mux, c[0], c[1], `{"title":"x"}`, uuid.Nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sin token: se esperaba 401, fue %d", c[0], c[1], rec.Code)
		}
	}
}

func TestAddHandler_UsesTheUserFromTheTokenAndReturnsTheSnapshot(t *testing.T) {
	svc := &fakeService{}
	user := uuid.New()

	rec := do(newMux(svc), "PUT", "/api/v1/interests/603", `{"title":"The Matrix","poster_path":"/m.jpg","user_id":"otro"}`, user)

	if rec.Code != http.StatusOK || svc.gotUser != user || svc.gotID != 603 || svc.gotTitle != "The Matrix" {
		t.Fatalf("respuesta o llamada inesperada: %d %s %+v", rec.Code, rec.Body.String(), svc)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["tmdb_movie_id"] != float64(603) || body["poster_path"] != "/m.jpg" || body["created_at"] == nil {
		t.Fatalf("JSON inesperado: %v", body)
	}
}

func TestAddHandler_RejectsBadInput(t *testing.T) {
	mux := newMux(&fakeService{})
	user := uuid.New()
	if rec := do(mux, "PUT", "/api/v1/interests/abc", `{"title":"x"}`, user); rec.Code != http.StatusBadRequest {
		t.Errorf("id no numérico: %d", rec.Code)
	}
	if rec := do(mux, "PUT", "/api/v1/interests/603", `no es json`, user); rec.Code != http.StatusBadRequest {
		t.Errorf("cuerpo inválido: %d", rec.Code)
	}
	svc := &fakeService{err: ErrInvalidTitle}
	if rec := do(newMux(svc), "PUT", "/api/v1/interests/603", `{"title":""}`, user); rec.Code != http.StatusBadRequest {
		t.Errorf("título vacío: %d", rec.Code)
	}
}

func TestRemoveHandler_Returns204(t *testing.T) {
	svc := &fakeService{}
	rec := do(newMux(svc), "DELETE", "/api/v1/interests/603", "", uuid.New())
	if rec.Code != http.StatusNoContent || svc.removed != 1 || svc.gotID != 603 {
		t.Fatalf("esperado 204 y una baja: %d %+v", rec.Code, svc)
	}
}

func TestListHandler_AlwaysReturnsAnArray(t *testing.T) {
	rec := do(newMux(&fakeService{}), "GET", "/api/v1/interests", "", uuid.New())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"interests":[]`) {
		t.Fatalf("sin elementos debe ser []: %d %s", rec.Code, rec.Body.String())
	}
	svc := &fakeService{list: []Interest{{TMDBMovieID: 1, Title: "A", CreatedAt: time.Unix(0, 0)}}}
	rec = do(newMux(svc), "GET", "/api/v1/interests", "", uuid.New())
	if !strings.Contains(rec.Body.String(), `"title":"A"`) {
		t.Fatalf("falta el elemento: %s", rec.Body.String())
	}
}
