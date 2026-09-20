package movies

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProvider_SearchCandidates_SendsExpectedRequest(t *testing.T) {
	var method, path, auth string
	var query map[string][]string
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		auth = r.Header.Get("Authorization")
		query = r.URL.Query()
		w.Write([]byte(`{"page":1,"results":[]}`))
	})

	if _, err := provider.SearchCandidates(context.Background(), "Amélie & Co: ¿Qué?"); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if method != http.MethodGet || path != "/search/movie" {
		t.Errorf("se esperaba GET /search/movie, fue %s %s", method, path)
	}
	if auth != "Bearer test-token" {
		t.Errorf("Authorization inesperado: %q", auth)
	}
	if got := query["query"]; len(got) != 1 || got[0] != "Amélie & Co: ¿Qué?" {
		t.Errorf("query debe llegar intacta (codificada por la URL), fue %q", got)
	}
	if got := query["page"]; len(got) != 1 || got[0] != "1" {
		t.Errorf("page esperado 1, fue %q", got)
	}
	// Una única búsqueda con query y page: el release_year se aplica
	// localmente en el resolver, no se envía a TMDB.
	if len(query) != 2 {
		t.Errorf("solo deben enviarse query y page, se enviaron %v", query)
	}
}

func TestProvider_SearchCandidates_MapsFields(t *testing.T) {
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{
			"page": 1,
			"results": [
				{"id": 194, "title": "Amélie", "original_title": "Le Fabuleux Destin d'Amélie Poulain",
				 "release_date": "2001-04-25", "poster_path": "/amelie.jpg", "popularity": 50.1},
				{"id": 2, "title": "Sin poster", "original_title": "Sin poster", "release_date": "", "poster_path": null},
				{"id": 3, "title": "Poster vacío", "original_title": "Poster vacío", "release_date": "2020-01-01", "poster_path": ""},
				{"id": 4, "title": "Sin campos opcionales"}
			]
		}`))
	})

	got, err := provider.SearchCandidates(context.Background(), "x")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("se esperaban 4 candidatos, hubo %d", len(got))
	}

	first := got[0]
	if first.ID != 194 || first.Title != "Amélie" || first.OriginalTitle != "Le Fabuleux Destin d'Amélie Poulain" ||
		first.ReleaseDate != "2001-04-25" {
		t.Errorf("mapeo inesperado: %+v", first)
	}
	if first.PosterPath == nil || *first.PosterPath != "/amelie.jpg" {
		t.Errorf("poster_path esperado /amelie.jpg, fue %v", first.PosterPath)
	}

	// poster_path null, vacío o ausente => nil (no un puntero a "").
	for _, i := range []int{1, 2, 3} {
		if got[i].PosterPath != nil {
			t.Errorf("candidato %d: poster_path debería ser nil, fue %q", got[i].ID, *got[i].PosterPath)
		}
	}
	// release_date vacía o ausente llega vacía: el consumidor decide.
	if got[1].ReleaseDate != "" || got[3].ReleaseDate != "" {
		t.Errorf("release_date vacía/ausente debe llegar vacía: %q / %q", got[1].ReleaseDate, got[3].ReleaseDate)
	}
}

// Los campos nuevos no se filtran al DTO que ve el cliente en /movies/*.
func TestMovieDTO_DoesNotExposeSearchOnlyFields(t *testing.T) {
	b, err := json.Marshal(Movie{ID: 1, Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"original_title", "vote_count"} {
		if strings.Contains(string(b), field) {
			t.Errorf("Movie no debe exponer %q: %s", field, b)
		}
	}
}

func TestProvider_SearchCandidates_StatusClassification(t *testing.T) {
	cases := []struct {
		status    int
		permanent bool
	}{
		// Definitivos: credenciales o parámetros; reintentar no lo arregla.
		{http.StatusBadRequest, true},
		{http.StatusUnauthorized, true},
		{http.StatusForbidden, true},
		{http.StatusNotFound, true},
		{http.StatusUnprocessableEntity, true},
		// Temporales.
		{http.StatusRequestTimeout, false},
		{http.StatusTooManyRequests, false},
		{http.StatusInternalServerError, false},
		{http.StatusBadGateway, false},
		{http.StatusServiceUnavailable, false},
		{http.StatusGatewayTimeout, false},
	}
	for _, c := range cases {
		t.Run(strconv.Itoa(c.status), func(t *testing.T) {
			provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(c.status)
				w.Write([]byte(`{"success":false,"status_code":7,"status_message":"detalle"}`))
			})

			_, err := provider.SearchCandidates(context.Background(), "x")
			if !errors.Is(err, ErrUpstream) {
				t.Fatalf("siempre debe ser ErrUpstream, fue %v", err)
			}
			if got := errors.Is(err, ErrUpstreamPermanent); got != c.permanent {
				t.Fatalf("status %d: ErrUpstreamPermanent esperado %v, fue %v", c.status, c.permanent, got)
			}
		})
	}
}

func TestProvider_SearchCandidates_MalformedJSONAndNetworkErrors_AreTemporary(t *testing.T) {
	malformed := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{no es json`)) })
	_, err := malformed.SearchCandidates(context.Background(), "x")
	if !errors.Is(err, ErrUpstream) || errors.Is(err, ErrUpstreamPermanent) {
		t.Errorf("JSON ilegible: debe ser ErrUpstream temporal, fue %v", err)
	}

	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	network := newTMDBProvider("t", url, &http.Client{Timeout: 2 * time.Second})
	_, err = network.SearchCandidates(context.Background(), "x")
	if !errors.Is(err, ErrUpstream) || errors.Is(err, ErrUpstreamPermanent) {
		t.Errorf("error de red: debe ser ErrUpstream temporal, fue %v", err)
	}
}

// El refactor a fetch() no cambia el comportamiento de Search/Popular, y su
// 401 también queda marcado como definitivo (los handlers siguen mapeando
// cualquier ErrUpstream a 502).
func TestProvider_Search_StillWrapsErrUpstream_AndMarksPermanent(t *testing.T) {
	provider := newTestProvider(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) })

	_, err := provider.Search(context.Background(), "x", 1, "es-ES")
	if !errors.Is(err, ErrUpstream) || !errors.Is(err, ErrUpstreamPermanent) {
		t.Fatalf("se esperaba ErrUpstream y ErrUpstreamPermanent, fue %v", err)
	}
}
