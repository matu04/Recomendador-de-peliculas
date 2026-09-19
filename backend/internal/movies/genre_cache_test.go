package movies

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// sharedCacheFake hace de Redis compartido entre "procesos" (varios Service).
type sharedCacheFake struct {
	mu       sync.Mutex
	data     map[string][]Genre
	locked   map[string]bool
	getErr   error
	setErr   error
	lockErr  error
	sets     []string
	releases int
}

func newSharedCacheFake() *sharedCacheFake {
	return &sharedCacheFake{data: map[string][]Genre{}, locked: map[string]bool{}}
}

func (c *sharedCacheFake) Get(_ context.Context, language string) ([]Genre, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.getErr != nil {
		return nil, false, c.getErr
	}
	genres, ok := c.data[language]
	return genres, ok, nil
}

func (c *sharedCacheFake) Set(_ context.Context, language string, genres []Genre) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.setErr != nil {
		return c.setErr
	}
	c.data[language] = genres
	c.sets = append(c.sets, language)
	return nil
}

func (c *sharedCacheFake) Lock(_ context.Context, language string) (func(), bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lockErr != nil {
		return nil, false, c.lockErr
	}
	if c.locked[language] {
		return nil, false, nil
	}
	c.locked[language] = true
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.locked[language] = false
		c.releases++
	}, true, nil
}

// countingProvider cuenta las llamadas a TMDB y puede retenerlas hasta que el test las libere.
type countingProvider struct {
	*fakeProvider
	calls  atomic.Int32
	gate   chan struct{} // si no es nil, Genres espera a que se cierre
	result []Genre
	err    error
}

func newCountingProvider(genres ...Genre) *countingProvider {
	return &countingProvider{fakeProvider: &fakeProvider{}, result: genres}
}

func (p *countingProvider) Genres(ctx context.Context, tmdbLanguage string) ([]Genre, error) {
	p.calls.Add(1)
	if p.gate != nil {
		<-p.gate
	}
	return p.result, p.err
}

var testGenres = []Genre{{ID: 28, Name: "Acción"}, {ID: 878, Name: "Ciencia ficción"}}

// serviceFor arma el Service de un "proceso" (API o worker) sobre la misma caché compartida.
func serviceFor(provider movieProvider, cache GenreCache) *Service {
	svc := NewService(provider).WithGenreCache(cache)
	svc.lockPoll = 5 * time.Millisecond
	svc.lockWait = 2 * time.Second
	return svc
}

// ---- la API y el worker reutilizan la misma información ----

func TestSharedGenres_APIAndWorkerReuseTheSameList(t *testing.T) {
	shared := newSharedCacheFake()
	apiProvider, workerProvider := newCountingProvider(testGenres...), newCountingProvider(Genre{ID: 1, Name: "no debe usarse"})
	api, worker := serviceFor(apiProvider, shared), serviceFor(workerProvider, shared)

	fromAPI, err := api.Genres(t.Context(), "es")
	if err != nil || len(fromAPI) != 2 {
		t.Fatalf("la API debe obtener la lista: %v, %v", fromAPI, err)
	}
	fromWorker, err := worker.Genres(t.Context(), "es")

	if err != nil || len(fromWorker) != 2 || fromWorker[1].Name != "Ciencia ficción" {
		t.Fatalf("el worker debe recibir la misma lista: %v, %v", fromWorker, err)
	}
	if apiProvider.calls.Load() != 1 || workerProvider.calls.Load() != 0 {
		t.Fatalf("una sola consulta a TMDB en total: api=%d worker=%d", apiProvider.calls.Load(), workerProvider.calls.Load())
	}
}

func TestSharedGenres_ListsAreSharedPerLanguage(t *testing.T) {
	shared := newSharedCacheFake()
	provider := newCountingProvider(testGenres...)
	api, worker := serviceFor(provider, shared), serviceFor(newCountingProvider(), shared)

	api.Genres(t.Context(), "es")
	api.Genres(t.Context(), "en")
	worker.Genres(t.Context(), "es")
	worker.Genres(t.Context(), "en")

	if provider.calls.Load() != 2 {
		t.Fatalf("una consulta por idioma (es y en), hubo %d", provider.calls.Load())
	}
	if len(shared.sets) != 2 {
		t.Fatalf("se guardan dos entradas, una por idioma: %v", shared.sets)
	}
}

func TestSharedGenres_ARestartedProcessReadsFromTheSharedCacheInsteadOfTMDB(t *testing.T) {
	shared := newSharedCacheFake()
	first := newCountingProvider(testGenres...)
	serviceFor(first, shared).Genres(t.Context(), "es")

	restartedProvider := newCountingProvider()
	if _, err := serviceFor(restartedProvider, shared).Genres(t.Context(), "es"); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if restartedProvider.calls.Load() != 0 {
		t.Fatal("un proceso nuevo debe leer la caché compartida, no volver a TMDB")
	}
}

// ---- concurrencia: una sola llamada externa ----

func TestSharedGenres_ConcurrentRequestsInOneProcessCallTMDBOnce(t *testing.T) {
	provider := newCountingProvider(testGenres...)
	provider.gate = make(chan struct{})
	svc := serviceFor(provider, newSharedCacheFake())

	var wg sync.WaitGroup
	results := make(chan int, 30)
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			genres, err := svc.Genres(t.Context(), "es")
			if err != nil {
				t.Errorf("error inesperado: %v", err)
			}
			results <- len(genres)
		}()
	}
	time.Sleep(50 * time.Millisecond) // que todas lleguen mientras TMDB "responde"
	close(provider.gate)
	wg.Wait()
	close(results)

	if provider.calls.Load() != 1 {
		t.Fatalf("30 peticiones simultáneas deben generar 1 sola llamada a TMDB, hubo %d", provider.calls.Load())
	}
	for n := range results {
		if n != 2 {
			t.Fatalf("todas deben recibir la lista completa, una recibió %d géneros", n)
		}
	}
}

func TestSharedGenres_ConcurrentProcessesCallTMDBOnce_TheLoserWaitsForTheWinner(t *testing.T) {
	shared := newSharedCacheFake()
	winnerProvider := newCountingProvider(testGenres...)
	winnerProvider.gate = make(chan struct{})
	loserProvider := newCountingProvider(Genre{ID: 1, Name: "no debe usarse"})
	winner, loser := serviceFor(winnerProvider, shared), serviceFor(loserProvider, shared)

	done := make(chan []Genre, 2)
	go func() { g, _ := winner.Genres(t.Context(), "es"); done <- g }()
	for winnerProvider.calls.Load() == 0 { // el ganador ya tiene el permiso y está en TMDB
		time.Sleep(time.Millisecond)
	}
	go func() { g, _ := loser.Genres(t.Context(), "es"); done <- g }()
	time.Sleep(60 * time.Millisecond) // el perdedor espera, no llama a TMDB
	if loserProvider.calls.Load() != 0 {
		t.Fatal("el proceso que no obtuvo el permiso no debe llamar a TMDB mientras espera")
	}
	close(winnerProvider.gate)

	for i := 0; i < 2; i++ {
		select {
		case g := <-done:
			if len(g) != 2 {
				t.Fatalf("ambos deben recibir la lista completa: %v", g)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("tiempo agotado esperando la lista")
		}
	}
	if winnerProvider.calls.Load() != 1 || loserProvider.calls.Load() != 0 {
		t.Fatalf("una única llamada a TMDB en total: ganador=%d perdedor=%d", winnerProvider.calls.Load(), loserProvider.calls.Load())
	}
	if shared.releases != 1 {
		t.Fatalf("el permiso debe liberarse: liberaciones=%d", shared.releases)
	}
}

func TestSharedGenres_TheWaiterGivesUpAfterTheLimitAndFetchesByItself(t *testing.T) {
	shared := newSharedCacheFake()
	shared.locked["es"] = true // otro proceso tiene el permiso y nunca deja la lista
	provider := newCountingProvider(testGenres...)
	svc := serviceFor(provider, shared)
	svc.lockWait = 40 * time.Millisecond

	genres, err := svc.Genres(t.Context(), "es")

	if err != nil || len(genres) != 2 || provider.calls.Load() != 1 {
		t.Fatalf("pasado el tiempo de espera debe consultar a TMDB por su cuenta: %v, %v, llamadas=%d", genres, err, provider.calls.Load())
	}
}

func TestSharedGenres_ThePermitIsReleasedEvenWhenTMDBFails(t *testing.T) {
	shared := newSharedCacheFake()
	provider := newCountingProvider()
	provider.err = ErrUpstream

	_, err := serviceFor(provider, shared).Genres(t.Context(), "es")

	if !errors.Is(err, ErrUpstream) || shared.releases != 1 || shared.locked["es"] {
		t.Fatalf("debe devolver el error y liberar el permiso: %v (liberaciones=%d)", err, shared.releases)
	}
}

// ---- errores de Redis y de TMDB: comportamiento controlado ----

func TestSharedGenres_RedisFailuresNeverFailTheRequest(t *testing.T) {
	cases := map[string]func(*sharedCacheFake){
		"no responde al leer":     func(c *sharedCacheFake) { c.getErr = errors.New("redis caído") },
		"no responde al guardar":  func(c *sharedCacheFake) { c.setErr = errors.New("redis caído") },
		"no responde al bloquear": func(c *sharedCacheFake) { c.lockErr = errors.New("redis caído") },
		"todo falla": func(c *sharedCacheFake) {
			c.getErr, c.setErr, c.lockErr = errors.New("x"), errors.New("x"), errors.New("x")
		},
	}
	for name, break_ := range cases {
		shared := newSharedCacheFake()
		break_(shared)
		provider := newCountingProvider(testGenres...)

		genres, err := serviceFor(provider, shared).Genres(t.Context(), "es")

		if err != nil || len(genres) != 2 || provider.calls.Load() != 1 {
			t.Errorf("%s: se debe seguir con TMDB sin fallar: %v, %v, llamadas=%d", name, genres, err, provider.calls.Load())
		}
	}
}

func TestSharedGenres_TMDBDownWithRedisEmpty_ReturnsTheErrorOrTheStaleLocalCopy(t *testing.T) {
	shared := newSharedCacheFake()
	provider := newCountingProvider(testGenres...)
	svc := serviceFor(provider, shared)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	// Sin copia previa: el error de TMDB llega al llamador.
	broken := newCountingProvider()
	broken.err = ErrUpstream
	if _, err := serviceFor(broken, newSharedCacheFake()).Genres(t.Context(), "es"); !errors.Is(err, ErrUpstream) {
		t.Fatalf("sin copia alguna se esperaba ErrUpstream, fue %v", err)
	}

	// Con una copia local vencida y Redis vacío (expiró): se sirve la copia.
	svc.Genres(t.Context(), "es")
	now = now.Add(2 * time.Hour) // vence la copia local; Redis "expiró"
	shared.mu.Lock()
	delete(shared.data, "es")
	shared.mu.Unlock()
	provider.err = ErrUpstream

	genres, err := svc.Genres(t.Context(), "es")

	if err != nil || len(genres) != 2 {
		t.Fatalf("con TMDB caído y una copia vencida se sirve la copia: %v, %v", genres, err)
	}
}

func TestSharedGenres_LocalCopyIsRefilledFromRedisNotFromTMDBAfterItsShortTTL(t *testing.T) {
	shared := newSharedCacheFake()
	provider := newCountingProvider(testGenres...)
	svc := serviceFor(provider, shared)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	svc.Genres(t.Context(), "es")

	now = now.Add(genresLocalTTLWithShared + time.Minute)
	if _, err := svc.Genres(t.Context(), "es"); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if provider.calls.Load() != 1 {
		t.Fatalf("vencida la copia local, se relee de Redis: TMDB sigue con 1 llamada, hubo %d", provider.calls.Load())
	}
}

func TestSharedGenres_WithoutASharedCacheBehavesAsBefore(t *testing.T) {
	provider := newCountingProvider(testGenres...)
	svc := NewService(provider)

	svc.Genres(t.Context(), "es")
	svc.Genres(t.Context(), "es")

	if provider.calls.Load() != 1 {
		t.Fatalf("la caché en memoria sigue funcionando sin Redis: %d llamadas", provider.calls.Load())
	}
}

func TestSharedGenres_InvalidLanguageNeverTouchesAnyCache(t *testing.T) {
	shared := newSharedCacheFake()
	provider := newCountingProvider(testGenres...)

	_, err := serviceFor(provider, shared).Genres(t.Context(), "fr")

	if !errors.Is(err, ErrInvalidLanguage) || provider.calls.Load() != 0 || len(shared.sets) != 0 {
		t.Fatalf("un idioma inválido se rechaza antes de cualquier caché: %v", err)
	}
}

func TestSharedGenres_ACancelledCallerDoesNotFailTheOthersWaitingForTheSameRefresh(t *testing.T) {
	provider := newCountingProvider(testGenres...)
	provider.gate = make(chan struct{})
	svc := serviceFor(provider, newSharedCacheFake())

	cancelled, cancel := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() { _, err := svc.Genres(cancelled, "es"); first <- err }()
	for provider.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	second := make(chan []Genre, 1)
	go func() { g, _ := svc.Genres(t.Context(), "es"); second <- g }()
	time.Sleep(30 * time.Millisecond)
	cancel() // la primera petición se cancela mientras TMDB "responde"
	close(provider.gate)

	select {
	case g := <-second:
		if len(g) != 2 {
			t.Fatalf("la segunda petición debe recibir la lista: %v", g)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("la segunda petición quedó colgada")
	}
	<-first
	if provider.calls.Load() != 1 {
		t.Fatalf("una sola llamada a TMDB: %d", provider.calls.Load())
	}
}
