package likes

import (
	"bytes"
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
	result    Like
	list      []Like
	err       error
	likedWith struct {
		userID      uuid.UUID
		tmdbMovieID int
		title       string
		posterPath  *string
	}
}

func (f *fakeService) Like(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Like, error) {
	f.likedWith.userID = userID
	f.likedWith.tmdbMovieID = tmdbMovieID
	f.likedWith.title = title
	f.likedWith.posterPath = posterPath
	return f.result, f.err
}

func (f *fakeService) Unlike(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	return f.err
}

func (f *fakeService) List(ctx context.Context, userID uuid.UUID) ([]Like, error) {
	return f.list, f.err
}

// authenticated envuelve el handler con auth.RequireAuth usando un JWT
// real, igual que lo hará el mux de producción. Así los tests ejercitan
// el mismo mecanismo de extracción de user_id que en runtime.
func authenticated(t *testing.T, handler http.HandlerFunc) (wrapped http.Handler, secret []byte, userID uuid.UUID) {
	t.Helper()
	secret = []byte("test-secret")
	userID = uuid.New()
	wrapped = auth.RequireAuth(secret)(handler)
	return wrapped, secret, userID
}

func withBearer(req *http.Request, secret []byte, userID uuid.UUID) *http.Request {
	token, _, _ := auth.GenerateToken(userID, secret, time.Hour)
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func TestLikeHandler_Success(t *testing.T) {
	poster := "/poster.jpg"
	svc := &fakeService{result: Like{TMDBMovieID: 603, Title: "The Matrix", PosterPath: &poster, CreatedAt: time.Now()}}
	handler, secret, userID := authenticated(t, LikeHandler(svc))

	body := bytes.NewBufferString(`{"title":"The Matrix","poster_path":"/poster.jpg"}`)
	req := withBearer(httptest.NewRequest(http.MethodPut, "/api/v1/likes/603", body), secret, userID)
	req.SetPathValue("tmdb_movie_id", "603")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d: %s", http.StatusOK, rec.Code, rec.Body.String())
	}
	if svc.likedWith.userID != userID {
		t.Fatalf("el userID pasado al service debe salir del JWT, fue %v", svc.likedWith.userID)
	}

	var resp likeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if resp.TMDBMovieID != 603 || resp.PosterPath == nil || *resp.PosterPath != "/poster.jpg" {
		t.Fatalf("respuesta inesperada: %+v", resp)
	}
}

func TestLikeHandler_NullPosterPath(t *testing.T) {
	svc := &fakeService{result: Like{TMDBMovieID: 603, Title: "The Matrix", PosterPath: nil, CreatedAt: time.Now()}}
	handler, secret, userID := authenticated(t, LikeHandler(svc))

	body := bytes.NewBufferString(`{"title":"The Matrix","poster_path":null}`)
	req := withBearer(httptest.NewRequest(http.MethodPut, "/api/v1/likes/603", body), secret, userID)
	req.SetPathValue("tmdb_movie_id", "603")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d", http.StatusOK, rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"poster_path":null`) {
		t.Fatalf("se esperaba poster_path null en la respuesta, fue: %s", rec.Body.String())
	}
}

func TestLikeHandler_InvalidTMDBMovieID(t *testing.T) {
	svc := &fakeService{}
	handler, secret, userID := authenticated(t, LikeHandler(svc))

	body := bytes.NewBufferString(`{"title":"The Matrix"}`)
	req := withBearer(httptest.NewRequest(http.MethodPut, "/api/v1/likes/abc", body), secret, userID)
	req.SetPathValue("tmdb_movie_id", "abc")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLikeHandler_NegativeTMDBMovieID(t *testing.T) {
	svc := &fakeService{}
	handler, secret, userID := authenticated(t, LikeHandler(svc))

	body := bytes.NewBufferString(`{"title":"The Matrix"}`)
	req := withBearer(httptest.NewRequest(http.MethodPut, "/api/v1/likes/-1", body), secret, userID)
	req.SetPathValue("tmdb_movie_id", "-1")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLikeHandler_MalformedJSON(t *testing.T) {
	svc := &fakeService{}
	handler, secret, userID := authenticated(t, LikeHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodPut, "/api/v1/likes/603", strings.NewReader("no es json")), secret, userID)
	req.SetPathValue("tmdb_movie_id", "603")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLikeHandler_BodyTooLarge(t *testing.T) {
	svc := &fakeService{}
	handler, secret, userID := authenticated(t, LikeHandler(svc))

	oversizedTitle := strings.Repeat("a", maxRequestBodyBytes+1)
	body := bytes.NewBufferString(`{"title":"` + oversizedTitle + `"}`)
	req := withBearer(httptest.NewRequest(http.MethodPut, "/api/v1/likes/603", body), secret, userID)
	req.SetPathValue("tmdb_movie_id", "603")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLikeHandler_EmptyTitle_MapsTo400(t *testing.T) {
	svc := &fakeService{err: ErrInvalidTitle}
	handler, secret, userID := authenticated(t, LikeHandler(svc))

	body := bytes.NewBufferString(`{"title":"   "}`)
	req := withBearer(httptest.NewRequest(http.MethodPut, "/api/v1/likes/603", body), secret, userID)
	req.SetPathValue("tmdb_movie_id", "603")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLikeHandler_RepositoryError_MapsTo500(t *testing.T) {
	svc := &fakeService{err: errNonSentinel("db down")}
	handler, secret, userID := authenticated(t, LikeHandler(svc))

	body := bytes.NewBufferString(`{"title":"The Matrix"}`)
	req := withBearer(httptest.NewRequest(http.MethodPut, "/api/v1/likes/603", body), secret, userID)
	req.SetPathValue("tmdb_movie_id", "603")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status esperado %d, recibido %d", http.StatusInternalServerError, rec.Code)
	}
	if strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("no debe filtrarse el detalle interno del error: %s", rec.Body.String())
	}
}

func TestLikeHandler_NoUserIDInContext(t *testing.T) {
	svc := &fakeService{}
	handler := LikeHandler(svc)

	body := bytes.NewBufferString(`{"title":"The Matrix"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/likes/603", body)
	req.SetPathValue("tmdb_movie_id", "603")
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestUnlikeHandler_Success(t *testing.T) {
	svc := &fakeService{}
	handler, secret, userID := authenticated(t, UnlikeHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodDelete, "/api/v1/likes/603", nil), secret, userID)
	req.SetPathValue("tmdb_movie_id", "603")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status esperado %d, recibido %d", http.StatusNoContent, rec.Code)
	}
}

func TestUnlikeHandler_InvalidTMDBMovieID(t *testing.T) {
	svc := &fakeService{}
	handler, secret, userID := authenticated(t, UnlikeHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodDelete, "/api/v1/likes/abc", nil), secret, userID)
	req.SetPathValue("tmdb_movie_id", "abc")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestUnlikeHandler_NoUserIDInContext(t *testing.T) {
	svc := &fakeService{}
	handler := UnlikeHandler(svc)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/likes/603", nil)
	req.SetPathValue("tmdb_movie_id", "603")
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestListLikesHandler_Empty(t *testing.T) {
	svc := &fakeService{list: []Like{}}
	handler, secret, userID := authenticated(t, ListLikesHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/likes", nil), secret, userID)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d", http.StatusOK, rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"likes":[]}` {
		t.Fatalf("se esperaba {\"likes\":[]}, fue: %s", rec.Body.String())
	}
}

func TestListLikesHandler_WithResults(t *testing.T) {
	svc := &fakeService{list: []Like{
		{TMDBMovieID: 603, Title: "The Matrix", CreatedAt: time.Now()},
		{TMDBMovieID: 604, Title: "The Matrix Reloaded", CreatedAt: time.Now()},
	}}
	handler, secret, userID := authenticated(t, ListLikesHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/likes", nil), secret, userID)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d", http.StatusOK, rec.Code)
	}

	var resp likesListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if len(resp.Likes) != 2 {
		t.Fatalf("se esperaban 2 likes, fueron %d", len(resp.Likes))
	}
}

func TestListLikesHandler_NoUserIDInContext(t *testing.T) {
	svc := &fakeService{}
	handler := ListLikesHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/likes", nil)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}

// errNonSentinel simula un error de repositorio que no es ninguno de los
// sentinel errors de negocio (ErrInvalidTMDBMovieID/ErrInvalidTitle).
type errNonSentinel string

func (e errNonSentinel) Error() string { return string(e) }
