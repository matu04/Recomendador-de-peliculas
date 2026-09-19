package movies

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newTestProvider(t *testing.T, handler http.HandlerFunc) *TMDBProvider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return newTMDBProvider("test-token", server.URL, &http.Client{Timeout: 2 * time.Second})
}

func TestProvider_Popular_Success(t *testing.T) {
	var gotAuth, gotPath, gotPage string
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotPage = r.URL.Query().Get("page")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"page": 1,
			"total_pages": 10,
			"total_results": 200,
			"results": [
				{"id": 1, "title": "Movie One", "poster_path": "/p1.jpg", "overview": "resumen", "release_date": "2024-01-01", "genre_ids": [1,2]}
			]
		}`))
	})

	result, err := provider.Popular(context.Background(), 1)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if gotAuth != "Bearer test-token" {
		t.Fatalf("header Authorization esperado 'Bearer test-token', fue %q", gotAuth)
	}
	if gotPath != "/movie/popular" {
		t.Fatalf("path esperado /movie/popular, fue %q", gotPath)
	}
	if gotPage != "1" {
		t.Fatalf("page esperado 1, fue %q", gotPage)
	}
	if len(result.Results) != 1 || result.Results[0].ID != 1 || result.Results[0].Title != "Movie One" {
		t.Fatalf("resultado inesperado: %+v", result)
	}
	if result.TotalPages != 10 || result.TotalResults != 200 {
		t.Fatalf("paginación inesperada: %+v", result)
	}
}

func TestProvider_Search_SendsQueryAndPage(t *testing.T) {
	var gotPath, gotQuery, gotPage string
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query().Get("query")
		gotPage = r.URL.Query().Get("page")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"page":2,"total_pages":3,"total_results":50,"results":[]}`))
	})

	result, err := provider.Search(context.Background(), "Jack Reacher", 2)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if gotPath != "/search/movie" {
		t.Fatalf("path esperado /search/movie, fue %q", gotPath)
	}
	if gotQuery != "Jack Reacher" {
		t.Fatalf("query esperada 'Jack Reacher', fue %q", gotQuery)
	}
	if gotPage != "2" {
		t.Fatalf("page esperado 2, fue %q", gotPage)
	}
	if result.Page != 2 {
		t.Fatalf("page de resultado esperado 2, fue %d", result.Page)
	}
}

func TestProvider_NonTwoxx_ReturnsErrUpstream(t *testing.T) {
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"success":false,"status_code":7,"status_message":"Invalid API key"}`))
	})

	_, err := provider.Popular(context.Background(), 1)
	if err == nil {
		t.Fatal("se esperaba un error")
	}
	if !isErrUpstream(err) {
		t.Fatalf("se esperaba ErrUpstream, fue: %v", err)
	}
}

func TestProvider_RateLimited_ReturnsErrUpstream(t *testing.T) {
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})

	_, err := provider.Popular(context.Background(), 1)
	if !isErrUpstream(err) {
		t.Fatalf("se esperaba ErrUpstream, fue: %v", err)
	}
}

func TestProvider_MalformedJSON_ReturnsErrUpstream(t *testing.T) {
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`no es json`))
	})

	_, err := provider.Popular(context.Background(), 1)
	if !isErrUpstream(err) {
		t.Fatalf("se esperaba ErrUpstream, fue: %v", err)
	}
}

func TestProvider_NetworkError_ReturnsErrUpstream(t *testing.T) {
	// Servidor que se cierra antes de la petición: fuerza un error de red.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	server.Close()

	provider := newTMDBProvider("test-token", server.URL, &http.Client{Timeout: 2 * time.Second})

	_, err := provider.Popular(context.Background(), 1)
	if !isErrUpstream(err) {
		t.Fatalf("se esperaba ErrUpstream, fue: %v", err)
	}
}

func isErrUpstream(err error) bool {
	return errors.Is(err, ErrUpstream)
}

func TestProvider_Genres_SendsLanguageAndParses(t *testing.T) {
	var gotPath, gotLanguage, gotAuth string
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotLanguage, gotAuth = r.URL.Path, r.URL.Query().Get("language"), r.Header.Get("Authorization")
		w.Write([]byte(`{"genres":[{"id":28,"name":"Acción"},{"id":12,"name":"Aventura"}]}`))
	})

	genres, err := provider.Genres(context.Background(), "es-ES")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if gotPath != "/genre/movie/list" || gotLanguage != "es-ES" || gotAuth != "Bearer test-token" {
		t.Fatalf("petición inesperada: path=%q language=%q auth=%q", gotPath, gotLanguage, gotAuth)
	}
	if len(genres) != 2 || genres[0] != (Genre{ID: 28, Name: "Acción"}) {
		t.Fatalf("géneros inesperados: %+v", genres)
	}
}

func TestProvider_Genres_UpstreamFailuresWrapErrUpstream(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"500":  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"json": func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`no es json`)) },
	}
	for name, handler := range cases {
		provider := newTestProvider(t, handler)
		if _, err := provider.Genres(context.Background(), "es-ES"); !errors.Is(err, ErrUpstream) {
			t.Fatalf("%s: se esperaba ErrUpstream, fue %v", name, err)
		}
	}
}
