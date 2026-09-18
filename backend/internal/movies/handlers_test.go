package movies

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeService struct {
	result PagedResult
	err    error
}

func (f *fakeService) Popular(ctx context.Context, page int) (PagedResult, error) {
	return f.result, f.err
}

func (f *fakeService) Search(ctx context.Context, query string, page int) (PagedResult, error) {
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
