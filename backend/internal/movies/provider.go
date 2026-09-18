package movies

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// defaultTMDBBaseURL es la URL oficial de TMDB. A propósito no es una
// variable de entorno: no hay ningún caso de uso real en el que el
// cliente necesite apuntar a otra URL en producción. Los tests la
// sustituyen mediante newTMDBProvider con un httptest.Server.
const defaultTMDBBaseURL = "https://api.themoviedb.org/3"

const providerTimeout = 5 * time.Second

// ErrUpstream indica que TMDB respondió con un error (no-2xx), un
// problema de red, un timeout, o un cuerpo que no se pudo interpretar.
// Nunca se expone el detalle interno al cliente HTTP; solo se loguea.
var ErrUpstream = errors.New("error consultando TMDB")

// tmdbResponse es la forma cruda de la respuesta de TMDB para
// /movie/popular y /search/movie. Solo se leen los campos que interesan.
type tmdbResponse struct {
	Page         int `json:"page"`
	TotalPages   int `json:"total_pages"`
	TotalResults int `json:"total_results"`
	Results      []struct {
		ID          int    `json:"id"`
		Title       string `json:"title"`
		PosterPath  string `json:"poster_path"`
		Overview    string `json:"overview"`
		ReleaseDate string `json:"release_date"`
	} `json:"results"`
}

type TMDBProvider struct {
	httpClient  *http.Client
	baseURL     string
	accessToken string
}

func NewTMDBProvider(accessToken string) *TMDBProvider {
	return newTMDBProvider(accessToken, defaultTMDBBaseURL, &http.Client{Timeout: providerTimeout})
}

func newTMDBProvider(accessToken, baseURL string, client *http.Client) *TMDBProvider {
	return &TMDBProvider{httpClient: client, baseURL: baseURL, accessToken: accessToken}
}

func (p *TMDBProvider) Popular(ctx context.Context, page int) (PagedResult, error) {
	return p.get(ctx, "/movie/popular", url.Values{
		"page": {strconv.Itoa(page)},
	})
}

func (p *TMDBProvider) Search(ctx context.Context, query string, page int) (PagedResult, error) {
	return p.get(ctx, "/search/movie", url.Values{
		"query": {query},
		"page":  {strconv.Itoa(page)},
	})
}

func (p *TMDBProvider) get(ctx context.Context, path string, query url.Values) (PagedResult, error) {
	reqURL := p.baseURL + path + "?" + query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return PagedResult{}, fmt.Errorf("%w: creando la petición: %v", ErrUpstream, err)
	}
	req.Header.Set("Authorization", "Bearer "+p.accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return PagedResult{}, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return PagedResult{}, fmt.Errorf("%w: status %d", ErrUpstream, resp.StatusCode)
	}

	var parsed tmdbResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return PagedResult{}, fmt.Errorf("%w: respuesta inválida: %v", ErrUpstream, err)
	}

	result := PagedResult{
		Page:         parsed.Page,
		TotalPages:   parsed.TotalPages,
		TotalResults: parsed.TotalResults,
		Results:      make([]Movie, 0, len(parsed.Results)),
	}
	for _, r := range parsed.Results {
		result.Results = append(result.Results, Movie{
			ID:          r.ID,
			Title:       r.Title,
			PosterPath:  r.PosterPath,
			Overview:    r.Overview,
			ReleaseDate: r.ReleaseDate,
		})
	}
	return result, nil
}
