package movies

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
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

// ErrUpstreamPermanent se envuelve JUNTO con ErrUpstream (errors.Is cumple
// con ambos) cuando TMDB rechazó la solicitud de forma definitiva: un 4xx
// distinto de 408 y 429 (credenciales inválidas, parámetros mal formados).
// Reintentar no lo arregla. Cualquier ErrUpstream sin este marcador
// (timeout, red, 429, 5xx, respuesta ilegible) se considera temporal.
var ErrUpstreamPermanent = errors.New("rechazo definitivo de TMDB")

// ErrMovieNotFound se envuelve junto con ErrUpstream cuando TMDB responde 404
// (no existe una película con ese id).
var ErrMovieNotFound = errors.New("película no encontrada")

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
		// Solo lo usa SearchCandidates; Movie (el DTO al cliente) no lo expone.
		OriginalTitle string `json:"original_title"`
		GenreIDs      []int  `json:"genre_ids"`
		VoteCount     int    `json:"vote_count"`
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

// NewTMDBProviderWithBaseURL apunta el proveedor a otra URL base. Existe SOLO para
// pruebas con un servidor de TMDB falso (ver docker-compose.fake.yml); en uso
// real siempre se usa NewTMDBProvider.
func NewTMDBProviderWithBaseURL(accessToken, baseURL string) *TMDBProvider {
	return newTMDBProvider(accessToken, strings.TrimRight(baseURL, "/"), &http.Client{Timeout: providerTimeout})
}

func newTMDBProvider(accessToken, baseURL string, client *http.Client) *TMDBProvider {
	return &TMDBProvider{httpClient: client, baseURL: baseURL, accessToken: accessToken}
}

// Popular devuelve las populares con los títulos en el idioma indicado (etiqueta
// de TMDB, por ejemplo "es-ES").
func (p *TMDBProvider) Popular(ctx context.Context, page int, tmdbLanguage string) (PagedResult, error) {
	return p.get(ctx, "/movie/popular", url.Values{
		"page":     {strconv.Itoa(page)},
		"language": {tmdbLanguage},
	})
}

func (p *TMDBProvider) Search(ctx context.Context, query string, page int, tmdbLanguage string) (PagedResult, error) {
	return p.get(ctx, "/search/movie", url.Values{
		"query":    {query},
		"page":     {strconv.Itoa(page)},
		"language": {tmdbLanguage},
	})
}

// SearchCandidates busca películas por título (solo la primera página) y
// devuelve los campos que necesita recommendations para identificar una
// película de forma confiable. Es una operación aparte de Search para no
// cambiar el DTO Movie que ve el cliente.
func (p *TMDBProvider) SearchCandidates(ctx context.Context, query string) ([]SearchCandidate, error) {
	parsed, err := p.fetch(ctx, "/search/movie", url.Values{
		"query": {query},
		"page":  {"1"},
	})
	if err != nil {
		return nil, err
	}

	candidates := make([]SearchCandidate, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		c := SearchCandidate{
			ID:            r.ID,
			Title:         r.Title,
			OriginalTitle: r.OriginalTitle,
			ReleaseDate:   r.ReleaseDate,
			GenreIDs:      r.GenreIDs,
			VoteCount:     r.VoteCount,
		}
		if r.PosterPath != "" {
			poster := r.PosterPath
			c.PosterPath = &poster
		}
		candidates = append(candidates, c)
	}
	return candidates, nil
}

func (p *TMDBProvider) get(ctx context.Context, path string, query url.Values) (PagedResult, error) {
	parsed, err := p.fetch(ctx, path, query)
	if err != nil {
		return PagedResult{}, err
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
			Title:       titleOrOriginal(r.Title, r.OriginalTitle),
			PosterPath:  r.PosterPath,
			Overview:    r.Overview,
			ReleaseDate: r.ReleaseDate,
		})
	}
	return result, nil
}

// titleOrOriginal evita títulos vacíos: si TMDB no informa el título en el
// idioma pedido, se usa el título original.
func titleOrOriginal(title, original string) string {
	if strings.TrimSpace(title) == "" {
		return original
	}
	return title
}

// fetch hace la petición GET y decodifica la respuesta paginada de TMDB.
func (p *TMDBProvider) fetch(ctx context.Context, path string, query url.Values) (tmdbResponse, error) {
	var parsed tmdbResponse
	if err := p.getJSON(ctx, path, query, &parsed); err != nil {
		return tmdbResponse{}, err
	}
	return parsed, nil
}

// Genres devuelve la lista de géneros de películas con los nombres en el
// idioma indicado (etiqueta de TMDB, por ejemplo "es-ES").
func (p *TMDBProvider) Genres(ctx context.Context, tmdbLanguage string) ([]Genre, error) {
	var parsed struct {
		Genres []Genre `json:"genres"`
	}
	if err := p.getJSON(ctx, "/genre/movie/list", url.Values{"language": {tmdbLanguage}}, &parsed); err != nil {
		return nil, err
	}
	if parsed.Genres == nil {
		return []Genre{}, nil
	}
	return parsed.Genres, nil
}

// tmdbVideo es un video de la ficha (solo lo que se lee).
type tmdbVideo struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Site     string `json:"site"`
	Type     string `json:"type"`
	Official bool   `json:"official"`
}

// youtubeKey: los ids de YouTube son alfanuméricos con guiones; se valida para
// que la clave nunca pueda romper el enlace que arma el cliente.
var youtubeKey = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)

// Detail devuelve la ficha de una película en el idioma indicado (etiqueta de
// TMDB, por ejemplo "es-ES"), con su tráiler si existe. Una sola llamada a TMDB
// (append_to_response=videos).
func (p *TMDBProvider) Detail(ctx context.Context, id int, tmdbLanguage string) (MovieDetail, error) {
	var parsed struct {
		ID            int     `json:"id"`
		Title         string  `json:"title"`
		OriginalTitle string  `json:"original_title"`
		Overview      string  `json:"overview"`
		PosterPath    *string `json:"poster_path"`
		ReleaseDate   string  `json:"release_date"`
		Runtime       *int    `json:"runtime"`
		Genres        []Genre `json:"genres"`
		Videos        struct {
			Results []tmdbVideo `json:"results"`
		} `json:"videos"`
	}
	query := url.Values{
		"language":               {tmdbLanguage},
		"append_to_response":     {"videos"},
		"include_video_language": {videoLanguages(tmdbLanguage)},
	}
	if err := p.getJSON(ctx, "/movie/"+strconv.Itoa(id), query, &parsed); err != nil {
		return MovieDetail{}, err
	}

	detail := MovieDetail{
		ID:          parsed.ID,
		Title:       titleOrOriginal(parsed.Title, parsed.OriginalTitle),
		Overview:    parsed.Overview,
		ReleaseDate: parsed.ReleaseDate,
		Genres:      parsed.Genres,
		Trailer:     pickTrailer(parsed.Videos.Results),
	}
	if parsed.PosterPath != nil {
		detail.PosterPath = *parsed.PosterPath
	}
	if parsed.Runtime != nil {
		detail.Runtime = *parsed.Runtime
	}
	if detail.Genres == nil {
		detail.Genres = []Genre{}
	}
	return detail, nil
}

// tmdbImage es un póster de /movie/{id}/images (solo lo que se lee). Language es
// nil cuando el póster no tiene idioma (sin texto).
type tmdbImage struct {
	FilePath    string  `json:"file_path"`
	Language    *string `json:"iso_639_1"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
}

// Poster devuelve el póster que se muestra en todas las pantallas,
// independientemente del idioma de la interfaz: el oficial en inglés; si no hay,
// uno sin texto (sin idioma); y si tampoco, el póster principal de la película
// en TMDB. Devuelve "" si la película no tiene ninguno.
func (p *TMDBProvider) Poster(ctx context.Context, id int) (string, error) {
	var images struct {
		Posters []tmdbImage `json:"posters"`
	}
	query := url.Values{"include_image_language": {"en,null"}}
	if err := p.getJSON(ctx, "/movie/"+strconv.Itoa(id)+"/images", query, &images); err != nil {
		return "", err
	}
	if path := pickPoster(images.Posters); path != "" {
		return path, nil
	}

	var detail struct {
		PosterPath *string `json:"poster_path"`
	}
	if err := p.getJSON(ctx, "/movie/"+strconv.Itoa(id), url.Values{"language": {"en-US"}}, &detail); err != nil {
		return "", err
	}
	if detail.PosterPath == nil {
		return "", nil
	}
	return *detail.PosterPath, nil
}

// pickPoster elige entre los pósters en inglés y, si no hay, entre los sin
// idioma; dentro de cada grupo, el mejor valorado por la comunidad de TMDB.
func pickPoster(posters []tmdbImage) string {
	best := func(match func(tmdbImage) bool) string {
		var chosen *tmdbImage
		for i := range posters {
			candidate := &posters[i]
			if candidate.FilePath == "" || !match(*candidate) {
				continue
			}
			if chosen == nil ||
				candidate.VoteAverage > chosen.VoteAverage ||
				(candidate.VoteAverage == chosen.VoteAverage && candidate.VoteCount > chosen.VoteCount) {
				chosen = candidate
			}
		}
		if chosen == nil {
			return ""
		}
		return chosen.FilePath
	}
	if path := best(func(i tmdbImage) bool { return i.Language != nil && *i.Language == "en" }); path != "" {
		return path
	}
	return best(func(i tmdbImage) bool { return i.Language == nil })
}

// videoLanguages: videos en el idioma pedido, en inglés y sin idioma, para que
// una película sin tráiler doblado igual muestre el original.
func videoLanguages(tmdbLanguage string) string {
	base, _, _ := strings.Cut(tmdbLanguage, "-")
	return base + ",en,null"
}

// pickTrailer elige el tráiler de YouTube: primero uno oficial; si no hay,
// cualquier tráiler. Devuelve nil si no hay ninguno utilizable.
func pickTrailer(videos []tmdbVideo) *Trailer {
	var fallback *Trailer
	for _, v := range videos {
		if v.Site != "YouTube" || v.Type != "Trailer" || !youtubeKey.MatchString(v.Key) {
			continue
		}
		trailer := &Trailer{Site: v.Site, Key: v.Key, Name: v.Name}
		if v.Official {
			return trailer
		}
		if fallback == nil {
			fallback = trailer
		}
	}
	return fallback
}

// getJSON hace la petición GET y decodifica el JSON en out. Todos los errores
// envuelven ErrUpstream; los rechazos definitivos además ErrUpstreamPermanent
// (ver isPermanentStatus).
func (p *TMDBProvider) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	reqURL := p.baseURL + path + "?" + query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return fmt.Errorf("%w: creando la petición: %v", ErrUpstream, err)
	}
	req.Header.Set("Authorization", "Bearer "+p.accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound {
			return fmt.Errorf("%w: status 404: %w: %w", ErrUpstream, ErrUpstreamPermanent, ErrMovieNotFound)
		}
		if isPermanentStatus(resp.StatusCode) {
			return fmt.Errorf("%w: status %d: %w", ErrUpstream, resp.StatusCode, ErrUpstreamPermanent)
		}
		return fmt.Errorf("%w: status %d", ErrUpstream, resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("%w: respuesta inválida: %v", ErrUpstream, err)
	}
	return nil
}

// isPermanentStatus: un 4xx es un rechazo que reintentar no arregla, salvo
// 408 (timeout de la petición) y 429 (rate limit), que son temporales.
func isPermanentStatus(status int) bool {
	return status >= 400 && status < 500 &&
		status != http.StatusRequestTimeout &&
		status != http.StatusTooManyRequests
}
