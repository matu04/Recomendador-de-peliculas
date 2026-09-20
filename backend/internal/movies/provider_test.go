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

	result, err := provider.Popular(context.Background(), 1, "es-ES")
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

	result, err := provider.Search(context.Background(), "Jack Reacher", 2, "es-ES")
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

	_, err := provider.Popular(context.Background(), 1, "es-ES")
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

	_, err := provider.Popular(context.Background(), 1, "es-ES")
	if !isErrUpstream(err) {
		t.Fatalf("se esperaba ErrUpstream, fue: %v", err)
	}
}

func TestProvider_MalformedJSON_ReturnsErrUpstream(t *testing.T) {
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`no es json`))
	})

	_, err := provider.Popular(context.Background(), 1, "es-ES")
	if !isErrUpstream(err) {
		t.Fatalf("se esperaba ErrUpstream, fue: %v", err)
	}
}

func TestProvider_NetworkError_ReturnsErrUpstream(t *testing.T) {
	// Servidor que se cierra antes de la petición: fuerza un error de red.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	server.Close()

	provider := newTMDBProvider("test-token", server.URL, &http.Client{Timeout: 2 * time.Second})

	_, err := provider.Popular(context.Background(), 1, "es-ES")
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

const detailBody = `{
	"id": 603, "title": "The Matrix", "overview": "Un hacker descubre la verdad.",
	"poster_path": "/poster.jpg", "release_date": "1999-03-31", "runtime": 136,
	"genres": [{"id": 28, "name": "Acción"}, {"id": 878, "name": "Ciencia ficción"}],
	"videos": {"results": [
		{"key": "AAAAAAAAAAA", "name": "Teaser", "site": "YouTube", "type": "Teaser", "official": true},
		{"key": "BBBBBBBBBBB", "name": "Fan trailer", "site": "YouTube", "type": "Trailer", "official": false},
		{"key": "CCCCCCCCCCC", "name": "Tráiler oficial", "site": "YouTube", "type": "Trailer", "official": true},
		{"key": "DDDDDDDDDDD", "name": "En Vimeo", "site": "Vimeo", "type": "Trailer", "official": true}
	]}
}`

func TestProvider_Detail_SendsQueryAndParses(t *testing.T) {
	var gotPath, gotLanguage, gotAppend, gotVideoLanguages, gotAuth string
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		q := r.URL.Query()
		gotLanguage, gotAppend, gotVideoLanguages = q.Get("language"), q.Get("append_to_response"), q.Get("include_video_language")
		w.Write([]byte(detailBody))
	})

	detail, err := provider.Detail(context.Background(), 603, "es-ES")

	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if gotPath != "/movie/603" || gotLanguage != "es-ES" || gotAppend != "videos" || gotVideoLanguages != "es,en,null" || gotAuth != "Bearer test-token" {
		t.Fatalf("petición inesperada: %q %q %q %q %q", gotPath, gotLanguage, gotAppend, gotVideoLanguages, gotAuth)
	}
	if detail.Title != "The Matrix" || detail.Runtime != 136 || detail.PosterPath != "/poster.jpg" || len(detail.Genres) != 2 {
		t.Fatalf("ficha inesperada: %+v", detail)
	}
	if detail.Trailer == nil || detail.Trailer.Key != "CCCCCCCCCCC" {
		t.Fatalf("debe elegir el tráiler oficial de YouTube: %+v", detail.Trailer)
	}
}

func TestProvider_Detail_MissingOptionalFields_AreZeroValues(t *testing.T) {
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id": 7, "title": "Sin datos", "poster_path": null, "runtime": null, "genres": null}`))
	})

	detail, err := provider.Detail(context.Background(), 7, "en-US")

	if err != nil || detail.PosterPath != "" || detail.Runtime != 0 || detail.Genres == nil || len(detail.Genres) != 0 || detail.Trailer != nil {
		t.Fatalf("los campos ausentes deben quedar vacíos, con géneros [] y sin tráiler: %+v (%v)", detail, err)
	}
}

func TestProvider_Detail_404_IsMovieNotFound(t *testing.T) {
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })

	_, err := provider.Detail(context.Background(), 1, "es-ES")

	if !errors.Is(err, ErrMovieNotFound) || !errors.Is(err, ErrUpstream) {
		t.Fatalf("se esperaba ErrMovieNotFound (y ErrUpstream), fue %v", err)
	}
}

func TestPickTrailer(t *testing.T) {
	cases := map[string]struct {
		videos  []tmdbVideo
		wantKey string
	}{
		"sin videos":                 {nil, ""},
		"solo teaser":                {[]tmdbVideo{{Key: "AAAAAAAAAAA", Site: "YouTube", Type: "Teaser", Official: true}}, ""},
		"otro sitio":                 {[]tmdbVideo{{Key: "AAAAAAAAAAA", Site: "Vimeo", Type: "Trailer", Official: true}}, ""},
		"clave con caracteres raros": {[]tmdbVideo{{Key: "abc\"><script>", Site: "YouTube", Type: "Trailer", Official: true}}, ""},
		"clave demasiado corta":      {[]tmdbVideo{{Key: "abc", Site: "YouTube", Type: "Trailer", Official: true}}, ""},
		"solo no oficial":            {[]tmdbVideo{{Key: "BBBBBBBBBBB", Site: "YouTube", Type: "Trailer"}}, "BBBBBBBBBBB"},
		"prefiere el oficial": {[]tmdbVideo{
			{Key: "BBBBBBBBBBB", Site: "YouTube", Type: "Trailer"},
			{Key: "CCCCCCCCCCC", Site: "YouTube", Type: "Trailer", Official: true},
		}, "CCCCCCCCCCC"},
		"entre no oficiales toma el primero": {[]tmdbVideo{
			{Key: "BBBBBBBBBBB", Site: "YouTube", Type: "Trailer"},
			{Key: "EEEEEEEEEEE", Site: "YouTube", Type: "Trailer"},
		}, "BBBBBBBBBBB"},
	}
	for name, tc := range cases {
		got := pickTrailer(tc.videos)
		if tc.wantKey == "" && got != nil {
			t.Errorf("%s: no debe haber tráiler, fue %+v", name, got)
		}
		if tc.wantKey != "" && (got == nil || got.Key != tc.wantKey) {
			t.Errorf("%s: se esperaba %q, fue %+v", name, tc.wantKey, got)
		}
	}
}

func TestProvider_SearchCandidates_ParsesGenreIDs(t *testing.T) {
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results":[
			{"id": 1, "title": "Con géneros", "original_title": "Con géneros", "release_date": "2000-01-01", "genre_ids": [27, 878]},
			{"id": 2, "title": "Sin géneros", "original_title": "Sin géneros", "release_date": "2001-01-01"}
		]}`))
	})

	candidates, err := provider.SearchCandidates(context.Background(), "x")

	if err != nil || len(candidates) != 2 {
		t.Fatalf("resultado inesperado: %+v, %v", candidates, err)
	}
	if len(candidates[0].GenreIDs) != 2 || candidates[0].GenreIDs[0] != 27 || candidates[0].GenreIDs[1] != 878 {
		t.Errorf("deben leerse los genre_ids de TMDB: %v", candidates[0].GenreIDs)
	}
	if len(candidates[1].GenreIDs) != 0 {
		t.Errorf("sin genre_ids queda vacío: %v", candidates[1].GenreIDs)
	}
}

func TestProvider_PopularAndSearch_SendLanguageAndFallBackToOriginalTitle(t *testing.T) {
	var gotLanguages []string
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		gotLanguages = append(gotLanguages, r.URL.Query().Get("language"))
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"page":1,"total_pages":1,"total_results":2,"results":[
			{"id": 1, "title": "El Padrino", "original_title": "The Godfather"},
			{"id": 2, "title": "", "original_title": "Sin traducción"}
		]}`))
	})

	popular, err := provider.Popular(context.Background(), 1, "es-ES")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if _, err := provider.Search(context.Background(), "x", 1, "en-US"); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(gotLanguages) != 2 || gotLanguages[0] != "es-ES" || gotLanguages[1] != "en-US" {
		t.Fatalf("idiomas enviados a TMDB inesperados: %v", gotLanguages)
	}
	if popular.Results[0].Title != "El Padrino" {
		t.Fatalf("título traducido esperado, fue %q", popular.Results[0].Title)
	}
	if popular.Results[1].Title != "Sin traducción" {
		t.Fatalf("sin traducción se esperaba el título original, fue %q", popular.Results[1].Title)
	}
}

func TestPickPoster_PrefersEnglishThenNoLanguage(t *testing.T) {
	es, en, none := "es", "en", (*string)(nil)
	posters := []tmdbImage{
		{FilePath: "/es.jpg", Language: &es, VoteAverage: 9},
		{FilePath: "/en-low.jpg", Language: &en, VoteAverage: 3},
		{FilePath: "/none.jpg", Language: none, VoteAverage: 8},
		{FilePath: "/en-best.jpg", Language: &en, VoteAverage: 5},
	}
	if got := pickPoster(posters); got != "/en-best.jpg" {
		t.Fatalf("debe elegir el mejor póster en inglés, fue %q", got)
	}
	if got := pickPoster([]tmdbImage{{FilePath: "/none.jpg"}, {FilePath: "/es.jpg", Language: &es}}); got != "/none.jpg" {
		t.Fatalf("sin inglés debe elegir uno sin idioma, fue %q", got)
	}
	if got := pickPoster([]tmdbImage{{FilePath: "/es.jpg", Language: &es}}); got != "" {
		t.Fatalf("un póster en otro idioma no es candidato, fue %q", got)
	}
}

func TestProvider_Poster_UsesEnglishImagesAndFallsBackToDetail(t *testing.T) {
	var paths []string
	var imageLanguages string
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/movie/1/images", "/movie/2/images":
			imageLanguages = r.URL.Query().Get("include_image_language")
			if r.URL.Path == "/movie/1/images" {
				w.Write([]byte(`{"posters": [{"file_path": "/en.jpg", "iso_639_1": "en", "vote_average": 5, "vote_count": 2}]}`))
				return
			}
			w.Write([]byte(`{"posters": []}`))
		case "/movie/2":
			if r.URL.Query().Get("language") != "en-US" {
				t.Errorf("el respaldo debe pedirse en inglés")
			}
			w.Write([]byte(`{"id": 2, "poster_path": "/default.jpg"}`))
		}
	})

	first, err := provider.Poster(context.Background(), 1)
	if err != nil || first != "/en.jpg" || imageLanguages != "en,null" {
		t.Fatalf("póster inesperado: %q, %v (idiomas=%q)", first, err, imageLanguages)
	}
	second, err := provider.Poster(context.Background(), 2)
	if err != nil || second != "/default.jpg" {
		t.Fatalf("sin inglés ni sin idioma debe usar el póster principal: %q, %v", second, err)
	}
}
