package movies

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeService struct {
	result PagedResult
	err    error

	genres         []Genre
	genresLanguage string
	detail         MovieDetail
	detailID       int
	detailLanguage string
	listLanguage   string
	poster         string
	posterID       int
}

func (f *fakeService) Detail(ctx context.Context, id int, language string) (MovieDetail, error) {
	f.detailID, f.detailLanguage = id, language
	return f.detail, f.err
}

func (f *fakeService) Poster(ctx context.Context, id int) (string, error) {
	f.posterID = id
	return f.poster, f.err
}

func (f *fakeService) Genres(ctx context.Context, language string) ([]Genre, error) {
	f.genresLanguage = language
	return f.genres, f.err
}

func (f *fakeService) Popular(ctx context.Context, page int, language string) (PagedResult, error) {
	f.listLanguage = language
	return f.result, f.err
}

func (f *fakeService) Search(ctx context.Context, query string, page int, language string) (PagedResult, error) {
	f.listLanguage = language
	return f.result, f.err
}

func TestPopularHandler_Success(t *testing.T) {
	svc := &fakeService{result: PagedResult{Page: 1, Results: []Movie{{ID: 1, Title: "Movie One"}}}}
	handler := PopularHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/popular", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d: %s", http.StatusOK, rec.Code, rec.Body.String())
	}

	var result PagedResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if len(result.Results) != 1 || result.Results[0].Title != "Movie One" {
		t.Fatalf("resultado inesperado: %+v", result)
	}
}

func TestPopularHandler_DefaultPage(t *testing.T) {
	svc := &fakeService{result: PagedResult{Page: 1}}
	handler := PopularHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/popular", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d", http.StatusOK, rec.Code)
	}
}

func TestPopularHandler_InvalidPage_NonNumeric(t *testing.T) {
	svc := &fakeService{}
	handler := PopularHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/popular?page=abc", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestPopularHandler_InvalidPage_Zero(t *testing.T) {
	svc := &fakeService{}
	handler := PopularHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/popular?page=0", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestPopularHandler_InvalidPage_Negative(t *testing.T) {
	svc := &fakeService{}
	handler := PopularHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/popular?page=-1", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestPopularHandler_InvalidPage_AboveMax(t *testing.T) {
	svc := &fakeService{}
	handler := PopularHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/popular?page=501", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestPopularHandler_UpstreamError_MapsTo502(t *testing.T) {
	svc := &fakeService{err: ErrUpstream}
	handler := PopularHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/popular", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadGateway, rec.Code)
	}

	var resp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if resp.Error == "" {
		t.Fatal("se esperaba un mensaje de error genérico")
	}
}

func TestSearchHandler_Success(t *testing.T) {
	svc := &fakeService{result: PagedResult{Page: 1, Results: []Movie{{ID: 2, Title: "Jack Reacher"}}}}
	handler := SearchHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/search?q=jack", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d: %s", http.StatusOK, rec.Code, rec.Body.String())
	}
}

func TestSearchHandler_MissingQuery(t *testing.T) {
	svc := &fakeService{}
	handler := SearchHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/search", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestSearchHandler_EmptyQuery(t *testing.T) {
	svc := &fakeService{}
	handler := SearchHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/search?q=", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestSearchHandler_InvalidPage(t *testing.T) {
	svc := &fakeService{}
	handler := SearchHandler(svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/search?q=matrix&page=501", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestGenresHandler_Success_ReturnsGenresAndPassesLanguage(t *testing.T) {
	svc := &fakeService{genres: []Genre{{ID: 28, Name: "Acción"}}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/movies/genres?language=en", nil)
	rec := httptest.NewRecorder()

	GenresHandler(svc)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("esperado 200, fue %d: %s", rec.Code, rec.Body.String())
	}
	var body genresResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if len(body.Genres) != 1 || body.Genres[0].Name != "Acción" || svc.genresLanguage != "en" {
		t.Fatalf("resultado inesperado: %+v (language=%q)", body, svc.genresLanguage)
	}
}

func TestGenresHandler_EmptyList_IsAnEmptyArrayNotNull(t *testing.T) {
	rec := httptest.NewRecorder()

	GenresHandler(&fakeService{})(rec, httptest.NewRequest(http.MethodGet, "/api/v1/movies/genres", nil))

	if !strings.Contains(rec.Body.String(), `"genres":[]`) {
		t.Fatalf("se esperaba un arreglo vacío, fue %s", rec.Body.String())
	}
}

func TestGenresHandler_ErrorMapping(t *testing.T) {
	cases := map[string]struct {
		err    error
		status int
	}{
		"idioma inválido": {ErrInvalidLanguage, http.StatusBadRequest},
		"TMDB caído":      {ErrUpstream, http.StatusBadGateway},
		"error interno":   {errors.New("boom"), http.StatusInternalServerError},
	}
	for name, tc := range cases {
		rec := httptest.NewRecorder()
		GenresHandler(&fakeService{err: tc.err})(rec, httptest.NewRequest(http.MethodGet, "/api/v1/movies/genres", nil))
		if rec.Code != tc.status {
			t.Errorf("%s: esperado %d, fue %d", name, tc.status, rec.Code)
		}
	}
}

func detailRequest(svc *fakeService, id string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/movies/{id}", DetailHandler(svc))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/movies/"+id+"?language=en", nil))
	return rec
}

func TestDetailHandler_Success(t *testing.T) {
	svc := &fakeService{detail: MovieDetail{ID: 603, Title: "The Matrix", Genres: []Genre{}, Trailer: &Trailer{Site: "YouTube", Key: "CCCCCCCCCCC"}}}

	rec := detailRequest(svc, "603")

	if rec.Code != http.StatusOK || svc.detailID != 603 || svc.detailLanguage != "en" {
		t.Fatalf("esperado 200 con id=603 y language=en, fue %d (id=%d, language=%q)", rec.Code, svc.detailID, svc.detailLanguage)
	}
	if !strings.Contains(rec.Body.String(), `"key":"CCCCCCCCCCC"`) {
		t.Fatalf("la ficha debe incluir el tráiler: %s", rec.Body.String())
	}
}

func TestDetailHandler_WithoutTrailer_TrailerIsNull(t *testing.T) {
	rec := detailRequest(&fakeService{detail: MovieDetail{ID: 1, Genres: []Genre{}}}, "1")

	if !strings.Contains(rec.Body.String(), `"trailer":null`) {
		t.Fatalf("sin tráiler debe serializarse como null: %s", rec.Body.String())
	}
}

func TestDetailHandler_ErrorMapping(t *testing.T) {
	cases := map[string]struct {
		id     string
		err    error
		status int
	}{
		"id no numérico":  {"abc", nil, http.StatusBadRequest},
		"id cero":         {"0", nil, http.StatusBadRequest},
		"idioma inválido": {"1", ErrInvalidLanguage, http.StatusBadRequest},
		"no existe":       {"1", ErrMovieNotFound, http.StatusNotFound},
		"TMDB caído":      {"1", ErrUpstream, http.StatusBadGateway},
		"error interno":   {"1", errors.New("boom"), http.StatusInternalServerError},
	}
	for name, tc := range cases {
		if rec := detailRequest(&fakeService{err: tc.err}, tc.id); rec.Code != tc.status {
			t.Errorf("%s: esperado %d, fue %d", name, tc.status, rec.Code)
		}
	}
}

func TestPopularAndSearchHandlers_PassLanguage(t *testing.T) {
	svc := &fakeService{result: PagedResult{}}

	PopularHandler(svc)(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/movies/popular?language=en", nil))
	if svc.listLanguage != "en" {
		t.Fatalf("popular: idioma esperado en, fue %q", svc.listLanguage)
	}

	SearchHandler(svc)(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/movies/search?q=matrix&language=es", nil))
	if svc.listLanguage != "es" {
		t.Fatalf("search: idioma esperado es, fue %q", svc.listLanguage)
	}
}

func TestPopularHandler_InvalidLanguage(t *testing.T) {
	svc := &fakeService{err: ErrInvalidLanguage}
	rec := httptest.NewRecorder()
	PopularHandler(svc)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/movies/popular?language=fr", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestPosterHandler(t *testing.T) {
	newMux := func(svc *fakeService) *http.ServeMux {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/movies/{id}/poster", PosterHandler(svc))
		return mux
	}
	do := func(svc *fakeService, id string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		newMux(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/movies/"+id+"/poster", nil))
		return rec
	}

	svc := &fakeService{poster: "/en.jpg"}
	rec := do(svc, "603")
	if rec.Code != http.StatusOK || svc.posterID != 603 || !strings.Contains(rec.Body.String(), `"poster_path":"/en.jpg"`) {
		t.Fatalf("respuesta inesperada: %d %s (id=%d)", rec.Code, rec.Body.String(), svc.posterID)
	}
	if rec := do(&fakeService{}, "abc"); rec.Code != http.StatusBadRequest {
		t.Fatalf("id inválido: se esperaba 400, fue %d", rec.Code)
	}
	if rec := do(&fakeService{err: ErrMovieNotFound}, "1"); rec.Code != http.StatusNotFound {
		t.Fatalf("película inexistente: se esperaba 404, fue %d", rec.Code)
	}
	if rec := do(&fakeService{err: ErrUpstream}, "1"); rec.Code != http.StatusBadGateway {
		t.Fatalf("error de TMDB: se esperaba 502, fue %d", rec.Code)
	}
}
