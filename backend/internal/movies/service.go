package movies

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"
)

const (
	minPage = 1
	maxPage = 500
)

// genresCacheTTL: la lista de géneros casi nunca cambia; se pide a TMDB como
// mucho una vez por día e idioma.
const genresCacheTTL = 24 * time.Hour

var (
	ErrInvalidPage     = errors.New("page inválido")
	ErrEmptyQuery      = errors.New("query vacía")
	ErrInvalidLanguage = errors.New("idioma no soportado")
	ErrInvalidMovieID  = errors.New("id de película inválido")
)

// tmdbLanguages traduce los idiomas de la aplicación a etiquetas de TMDB.
var tmdbLanguages = map[string]string{"es": "es-ES", "en": "en-US"}

// DefaultLanguage se usa cuando el cliente no indica idioma.
const DefaultLanguage = "es"

// movieProvider es la interfaz mínima que Service necesita del proveedor
// de películas. Se define del lado consumidor para poder testear el
// Service con un fake, sin llamar a TMDB. *TMDBProvider la satisface
// sin cambios.
type movieProvider interface {
	Popular(ctx context.Context, page int) (PagedResult, error)
	Search(ctx context.Context, query string, page int) (PagedResult, error)
	Genres(ctx context.Context, tmdbLanguage string) ([]Genre, error)
	Detail(ctx context.Context, id int, tmdbLanguage string) (MovieDetail, error)
}

type cachedGenres struct {
	genres    []Genre
	expiresAt time.Time
}

type Service struct {
	provider movieProvider

	// Caché en memoria de la lista de géneros por idioma. now se inyecta solo
	// para que los tests controlen el paso del tiempo.
	now        func() time.Time
	mu         sync.Mutex
	genreCache map[string]cachedGenres
}

func NewService(provider movieProvider) *Service {
	return &Service{provider: provider, now: time.Now, genreCache: make(map[string]cachedGenres)}
}

func (s *Service) Popular(ctx context.Context, page int) (PagedResult, error) {
	if !validPage(page) {
		return PagedResult{}, ErrInvalidPage
	}
	return s.provider.Popular(ctx, page)
}

func (s *Service) Search(ctx context.Context, query string, page int) (PagedResult, error) {
	if query == "" {
		return PagedResult{}, ErrEmptyQuery
	}
	if !validPage(page) {
		return PagedResult{}, ErrInvalidPage
	}
	return s.provider.Search(ctx, query, page)
}

func validPage(page int) bool {
	return page >= minPage && page <= maxPage
}

// Genres devuelve los géneros de películas en el idioma pedido ("es" o "en";
// vacío = español), con caché. Si TMDB falla al renovar y hay una copia vencida,
// se sirve esa copia: los géneros casi no cambian y es mejor que un error.
func (s *Service) Genres(ctx context.Context, language string) ([]Genre, error) {
	if language == "" {
		language = DefaultLanguage
	}
	tmdbLanguage, ok := tmdbLanguages[language]
	if !ok {
		return nil, ErrInvalidLanguage
	}

	s.mu.Lock()
	cached, found := s.genreCache[language]
	s.mu.Unlock()
	if found && s.now().Before(cached.expiresAt) {
		return cached.genres, nil
	}

	genres, err := s.provider.Genres(ctx, tmdbLanguage)
	if err != nil {
		if found {
			log.Printf("no se pudo renovar la lista de géneros (%s), se usa la copia anterior: %v", language, err)
			return cached.genres, nil
		}
		return nil, err
	}

	s.mu.Lock()
	s.genreCache[language] = cachedGenres{genres: genres, expiresAt: s.now().Add(genresCacheTTL)}
	s.mu.Unlock()
	return genres, nil
}

// Detail devuelve la ficha de una película en el idioma pedido ("es" o "en";
// vacío = español). No se cachea: se consulta al abrir una ficha.
func (s *Service) Detail(ctx context.Context, id int, language string) (MovieDetail, error) {
	if id <= 0 {
		return MovieDetail{}, ErrInvalidMovieID
	}
	if language == "" {
		language = DefaultLanguage
	}
	tmdbLanguage, ok := tmdbLanguages[language]
	if !ok {
		return MovieDetail{}, ErrInvalidLanguage
	}
	return s.provider.Detail(ctx, id, tmdbLanguage)
}
