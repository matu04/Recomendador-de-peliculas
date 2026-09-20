package watched

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/auth"
)

type fakeWatchedService struct {
	err        error
	gotUser    uuid.UUID
	gotID      int
	gotTitle   string
	gotRating  *int
	unwatched  int
	cleared    int
	listResult []Watch
}

func (f *fakeWatchedService) MarkWatched(ctx context.Context, userID uuid.UUID, id int, title string, poster *string, rating *int) (Watch, error) {
	f.gotUser, f.gotID, f.gotTitle, f.gotRating = userID, id, title, rating
	return Watch{TMDBMovieID: id, Title: title, Rating: rating, CreatedAt: time.Unix(0, 0), UpdatedAt: time.Unix(0, 0)}, f.err
}

func (f *fakeWatchedService) Unwatch(ctx context.Context, userID uuid.UUID, id int) error {
	f.gotUser, f.gotID = userID, id
	f.unwatched++
	return f.err
}

func (f *fakeWatchedService) ClearRating(ctx context.Context, userID uuid.UUID, id int) error {
	f.gotUser, f.gotID = userID, id
	f.cleared++
	return f.err
}

func (f *fakeWatchedService) List(ctx context.Context, userID uuid.UUID) ([]Watch, error) {
	f.gotUser = userID
	return f.listResult, f.err
}

var testSecret = []byte("watched-test-secret")

// newMux registra las mismas rutas que cmd/api/main.go, detrás de RequireAuth.
func newMux(svc watchedService) *http.ServeMux {
	requireAuth := auth.RequireAuth(testSecret)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/watched", requireAuth(ListHandler(svc)))
	mux.Handle("PUT /api/v1/watched/{tmdb_movie_id}", requireAuth(MarkWatchedHandler(svc)))
	mux.Handle("DELETE /api/v1/watched/{tmdb_movie_id}", requireAuth(UnwatchHandler(svc)))
	mux.Handle("DELETE /api/v1/watched/{tmdb_movie_id}/rating", requireAuth(ClearRatingHandler(svc)))
	return mux
}

// do ejecuta la petición con el token de user (sin token si es uuid.Nil): el
// user_id sale siempre del JWT, nunca del body ni del path.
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
	mux := newMux(&fakeWatchedService{})
	for _, c := range [][2]string{
		{"GET", "/api/v1/watched"}, {"PUT", "/api/v1/watched/1"},
		{"DELETE", "/api/v1/watched/1"}, {"DELETE", "/api/v1/watched/1/rating"},
	} {
		if rec := do(mux, c[0], c[1], `{"title":"x"}`, uuid.Nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sin usuario: esperado 401, fue %d", c[0], c[1], rec.Code)
		}
	}
}

func TestMarkWatchedHandler_PassesUserFromContextAndRating(t *testing.T) {
	svc := &fakeWatchedService{}
	user := uuid.New()
	rec := do(newMux(svc), "PUT", "/api/v1/watched/603", `{"title":"The Matrix","poster_path":"/p.jpg","rating":4}`, user)

	if rec.Code != http.StatusOK || svc.gotUser != user || svc.gotID != 603 || svc.gotRating == nil || *svc.gotRating != 4 {
		t.Fatalf("respuesta o llamada inesperada: %d %+v", rec.Code, svc)
	}
	if !strings.Contains(rec.Body.String(), `"rating":4`) {
		t.Fatalf("la respuesta debe incluir rating: %s", rec.Body.String())
	}
}

func TestMarkWatchedHandler_WithoutRating_SendsNil(t *testing.T) {
	svc := &fakeWatchedService{}
	rec := do(newMux(svc), "PUT", "/api/v1/watched/603", `{"title":"The Matrix"}`, uuid.New())

	if rec.Code != http.StatusOK || svc.gotRating != nil {
		t.Fatalf("sin rating el servicio debe recibir nil: %d %v", rec.Code, svc.gotRating)
	}
	if !strings.Contains(rec.Body.String(), `"rating":null`) {
		t.Fatalf("rating debe serializarse como null: %s", rec.Body.String())
	}
}

func TestMarkWatchedHandler_BadInput(t *testing.T) {
	mux := newMux(&fakeWatchedService{})
	user := uuid.New()
	cases := []struct{ path, body string }{
		{"/api/v1/watched/abc", `{"title":"x"}`},
		{"/api/v1/watched/0", `{"title":"x"}`},
		{"/api/v1/watched/603", `no es json`},
		{"/api/v1/watched/603", `{"title":"x","rating":"cinco"}`},
	}
	for _, c := range cases {
		if rec := do(mux, "PUT", c.path, c.body, user); rec.Code != http.StatusBadRequest {
			t.Errorf("%s %q: esperado 400, fue %d", c.path, c.body, rec.Code)
		}
	}
}

func TestMarkWatchedHandler_InvalidRatingFromService_Is400(t *testing.T) {
	svc := &fakeWatchedService{err: ErrInvalidRating}
	if rec := do(newMux(svc), "PUT", "/api/v1/watched/1", `{"title":"x","rating":9}`, uuid.New()); rec.Code != http.StatusBadRequest {
		t.Fatalf("esperado 400, fue %d", rec.Code)
	}
}

func TestDeleteHandlers_Return204AndUseTokenUser(t *testing.T) {
	svc := &fakeWatchedService{}
	mux := newMux(svc)
	user := uuid.New()

	if rec := do(mux, "DELETE", "/api/v1/watched/7", "", user); rec.Code != http.StatusNoContent || svc.unwatched != 1 || svc.gotUser != user {
		t.Fatalf("Unwatch: %d %+v", rec.Code, svc)
	}
	if rec := do(mux, "DELETE", "/api/v1/watched/7/rating", "", user); rec.Code != http.StatusNoContent || svc.cleared != 1 {
		t.Fatalf("ClearRating: %d %+v", rec.Code, svc)
	}
}

func TestListHandler_EmptyIsArrayNotNull(t *testing.T) {
	rec := do(newMux(&fakeWatchedService{}), "GET", "/api/v1/watched", "", uuid.New())
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"watched":[]`) {
		t.Fatalf("esperado 200 con lista vacía: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHandlers_UnexpectedError_Is500WithoutDetail(t *testing.T) {
	svc := &fakeWatchedService{err: context.DeadlineExceeded}
	rec := do(newMux(svc), "DELETE", "/api/v1/watched/1", "", uuid.New())
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "deadline") {
		t.Fatalf("esperado 500 genérico: %d %s", rec.Code, rec.Body.String())
	}
}
