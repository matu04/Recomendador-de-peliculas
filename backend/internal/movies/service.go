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

const (
	// genresCacheTTL: la lista de géneros casi nunca cambia. Sin caché compartida
	// (un solo proceso), se pide a TMDB como mucho una vez por día e idioma.
	genresCacheTTL = 24 * time.Hour

	// genresLocalTTLWithShared: con caché compartida, la copia en memoria es solo
	// un atajo que se vuelve a llenar desde Redis (barato) cada hora; la fuente de
	// verdad y la expiración de 24 h las lleva Redis.
	genresLocalTTLWithShared = time.Hour

	// genresLoadTimeout acota una renovación (independiente de la petición que la
	// disparó, para que la cancelación de una no falle a las que esperan).
	genresLoadTimeout = 20 * time.Second
)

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
	Popular(ctx context.Context, page int, tmdbLanguage string) (PagedResult, error)
	Search(ctx context.Context, query string, page int, tmdbLanguage string) (PagedResult, error)
	Genres(ctx context.Context, tmdbLanguage string) ([]Genre, error)
	Detail(ctx context.Context, id int, tmdbLanguage string) (MovieDetail, error)
	Poster(ctx context.Context, id int) (string, error)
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

	// Caché compartida entre procesos (opcional) y coordinación de renovaciones.
	shared   GenreCache
	inflight map[string]*genresCall // renovaciones en curso en ESTE proceso, por idioma
	lockWait time.Duration
	lockPoll time.Duration

	// Caché en memoria del póster elegido por película (ver Poster).
	posterMu    sync.Mutex
	posterCache map[int]cachedPoster
}

type cachedPoster struct {
	path      string
	expiresAt time.Time
}

// posterCacheTTL: el póster elegido casi nunca cambia; se consulta a TMDB como
// mucho una vez por día y película.
const posterCacheTTL = 24 * time.Hour

// genresCall es una renovación en curso: quienes piden el mismo idioma mientras
// tanto esperan su resultado en vez de llamar otra vez a TMDB (single-flight).
type genresCall struct {
	done   chan struct{}
	genres []Genre
	err    error
}

func NewService(provider movieProvider) *Service {
	return &Service{
		provider:   provider,
		now:        time.Now,
		genreCache: make(map[string]cachedGenres),
		inflight:   make(map[string]*genresCall),
		lockWait:   genresLockWait,
		lockPoll:   genresLockPoll,

		posterCache: make(map[int]cachedPoster),
	}
}

// WithGenreCache agrega la caché compartida entre procesos (la API y el worker la
// usan sobre el mismo Redis). Sin ella, cada proceso cuida solo su memoria.
func (s *Service) WithGenreCache(cache GenreCache) *Service {
	s.shared = cache
	return s
}

// Popular devuelve las populares con los títulos en el idioma pedido ("es" o
// "en"; vacío = español).
func (s *Service) Popular(ctx context.Context, page int, language string) (PagedResult, error) {
	if !validPage(page) {
		return PagedResult{}, ErrInvalidPage
	}
	tmdbLanguage, err := tmdbLanguageFor(language)
	if err != nil {
		return PagedResult{}, err
	}
	return s.provider.Popular(ctx, page, tmdbLanguage)
}

func (s *Service) Search(ctx context.Context, query string, page int, language string) (PagedResult, error) {
	if query == "" {
		return PagedResult{}, ErrEmptyQuery
	}
	if !validPage(page) {
		return PagedResult{}, ErrInvalidPage
	}
	tmdbLanguage, err := tmdbLanguageFor(language)
	if err != nil {
		return PagedResult{}, err
	}
	return s.provider.Search(ctx, query, page, tmdbLanguage)
}

// tmdbLanguageFor traduce el idioma de la aplicación ("" = el por defecto) a la
// etiqueta de TMDB.
func tmdbLanguageFor(language string) (string, error) {
	if language == "" {
		language = DefaultLanguage
	}
	tmdbLanguage, ok := tmdbLanguages[language]
	if !ok {
		return "", ErrInvalidLanguage
	}
	return tmdbLanguage, nil
}

func validPage(page int) bool {
	return page >= minPage && page <= maxPage
}

// Genres devuelve los géneros de películas en el idioma pedido ("es" o "en";
// vacío = español). Capas, de más barata a más cara:
//
//  1. memoria de este proceso;
//  2. caché compartida en Redis (la comparten la API y el worker);
//  3. TMDB, que se consulta una sola vez aunque lleguen muchas peticiones a la vez
//     (dentro del proceso por single-flight y entre procesos con un permiso en Redis).
//
// Si Redis falla se registra y se sigue con TMDB. Si TMDB falla al renovar y hay
// una copia vencida en memoria, se sirve esa copia: es mejor que un error.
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

	genres, err := s.refreshGenres(ctx, language, tmdbLanguage)
	if err != nil {
		if found {
			log.Printf("no se pudo renovar la lista de géneros (%s), se usa la copia anterior: %v", language, err)
			return cached.genres, nil
		}
		return nil, err
	}
	return genres, nil
}

// refreshGenres deja pasar a UNA sola renovación por idioma a la vez; el resto
// espera su resultado.
func (s *Service) refreshGenres(ctx context.Context, language, tmdbLanguage string) ([]Genre, error) {
	s.mu.Lock()
	if call, running := s.inflight[language]; running {
		s.mu.Unlock()
		select {
		case <-call.done:
			return call.genres, call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &genresCall{done: make(chan struct{})}
	s.inflight[language] = call
	s.mu.Unlock()

	// La renovación no depende de la petición que la disparó: si esa se cancela,
	// las demás que esperan igual reciben la lista.
	loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), genresLoadTimeout)
	defer cancel()
	call.genres, call.err = s.loadGenres(loadCtx, language, tmdbLanguage)

	s.mu.Lock()
	delete(s.inflight, language)
	s.mu.Unlock()
	close(call.done)
	return call.genres, call.err
}

// loadGenres busca la lista en la caché compartida y, si no está, la pide a TMDB
// siendo el único proceso que lo hace (permiso en Redis).
func (s *Service) loadGenres(ctx context.Context, language, tmdbLanguage string) ([]Genre, error) {
	if s.shared != nil {
		if genres, ok := s.sharedGet(ctx, language); ok {
			return genres, nil
		}

		release, acquired, err := s.shared.Lock(ctx, language)
		switch {
		case err != nil:
			log.Printf("caché de géneros: no se pudo pedir el permiso de renovación (%s), se sigue sin él: %v", language, err)
		case acquired:
			defer release()
			// Otro proceso pudo dejar la lista mientras se pedía el permiso.
			if genres, ok := s.sharedGet(ctx, language); ok {
				return genres, nil
			}
		default:
			// Otro proceso la está renovando: esperar su resultado en vez de duplicar la llamada.
			if genres, ok := s.waitForShared(ctx, language); ok {
				return genres, nil
			}
			log.Printf("caché de géneros: la renovación de otro proceso (%s) no apareció a tiempo, se consulta a TMDB", language)
		}
	}

	genres, err := s.provider.Genres(ctx, tmdbLanguage)
	if err != nil {
		return nil, err
	}
	s.storeLocal(language, genres)
	if s.shared != nil {
		if err := s.shared.Set(ctx, language, genres); err != nil {
			log.Printf("caché de géneros: no se pudo guardar en la caché compartida (%s): %v", language, err)
		}
	}
	return genres, nil
}

// sharedGet lee la caché compartida; un error de Redis se registra y cuenta como ausente.
func (s *Service) sharedGet(ctx context.Context, language string) ([]Genre, bool) {
	genres, found, err := s.shared.Get(ctx, language)
	if err != nil {
		log.Printf("caché de géneros: Redis no respondió (%s), se sigue con TMDB: %v", language, err)
		return nil, false
	}
	if !found {
		return nil, false
	}
	s.storeLocal(language, genres)
	return genres, true
}

// waitForShared espera hasta lockWait a que aparezca la lista en la caché compartida.
func (s *Service) waitForShared(ctx context.Context, language string) ([]Genre, bool) {
	deadline := time.NewTimer(s.lockWait)
	defer deadline.Stop()
	ticker := time.NewTicker(s.lockPoll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, false
		case <-deadline.C:
			return nil, false
		case <-ticker.C:
			if genres, ok := s.sharedGet(ctx, language); ok {
				return genres, true
			}
		}
	}
}

func (s *Service) storeLocal(language string, genres []Genre) {
	ttl := genresCacheTTL
	if s.shared != nil {
		ttl = genresLocalTTLWithShared
	}
	s.mu.Lock()
	s.genreCache[language] = cachedGenres{genres: genres, expiresAt: s.now().Add(ttl)}
	s.mu.Unlock()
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

// Poster devuelve el póster de la película que se muestra en toda la interfaz
// (oficial en inglés, con alternativas: ver TMDBProvider.Poster). Es independiente
// del idioma del usuario. Se cachea en memoria para no consultar a TMDB cada vez
// que se muestra el mismo póster; los errores no se cachean. "" = sin póster.
func (s *Service) Poster(ctx context.Context, id int) (string, error) {
	if id <= 0 {
		return "", ErrInvalidMovieID
	}

	s.posterMu.Lock()
	cached, found := s.posterCache[id]
	s.posterMu.Unlock()
	if found && s.now().Before(cached.expiresAt) {
		return cached.path, nil
	}

	path, err := s.provider.Poster(ctx, id)
	if err != nil {
		return "", err
	}
	s.posterMu.Lock()
	s.posterCache[id] = cachedPoster{path: path, expiresAt: s.now().Add(posterCacheTTL)}
	s.posterMu.Unlock()
	return path, nil
}
