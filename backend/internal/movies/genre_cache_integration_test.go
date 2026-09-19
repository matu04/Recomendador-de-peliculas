//go:build integration

package movies

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Usan Redis REAL (TEST_REDIS_ADDR) con un prefijo de claves propio por test: no
// tocan las claves de producción y solo borran las suyas. Se saltan sin la variable.
func newRedisForTest(t *testing.T) (*redis.Client, string) {
	t.Helper()
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR no está seteada, se salta el test de integración")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	prefix := "test:movies:genres:" + uuid.NewString()
	t.Cleanup(func() {
		client.Del(context.Background(), prefix+":es", prefix+":en", prefix+":es:lock", prefix+":en:lock")
		client.Close()
	})
	if err := client.Ping(t.Context()).Err(); err != nil {
		t.Fatalf("no se pudo conectar a Redis de test: %v", err)
	}
	return client, prefix
}

func TestRedisGenreCache_RoundTripWithExpiration(t *testing.T) {
	client, prefix := newRedisForTest(t)
	cache := newRedisGenreCacheWithPrefix(client, prefix)

	if _, found, err := cache.Get(t.Context(), "es"); err != nil || found {
		t.Fatalf("antes de guardar no debe haber nada: found=%v err=%v", found, err)
	}
	if err := cache.Set(t.Context(), "es", testGenres); err != nil {
		t.Fatalf("Set falló: %v", err)
	}

	got, found, err := cache.Get(t.Context(), "es")
	if err != nil || !found || len(got) != 2 || got[1].Name != "Ciencia ficción" {
		t.Fatalf("lectura inesperada: %v found=%v err=%v", got, found, err)
	}
	ttl := client.TTL(t.Context(), prefix+":es").Val()
	if ttl <= 0 || ttl > genresSharedTTL {
		t.Fatalf("la entrada debe expirar dentro de %v, TTL=%v", genresSharedTTL, ttl)
	}
	if _, found, _ := cache.Get(t.Context(), "en"); found {
		t.Fatal("las listas se guardan por idioma: 'en' no debe aparecer")
	}
}

func TestRedisGenreCache_CorruptContentIsAMissAndGetsOverwritten(t *testing.T) {
	client, prefix := newRedisForTest(t)
	cache := newRedisGenreCacheWithPrefix(client, prefix)
	client.Set(t.Context(), prefix+":es", "esto no es JSON", time.Minute)

	if _, found, err := cache.Get(t.Context(), "es"); err != nil || found {
		t.Fatalf("contenido corrupto: se trata como ausente sin error (found=%v err=%v)", found, err)
	}
	if err := cache.Set(t.Context(), "es", testGenres); err != nil {
		t.Fatalf("Set falló: %v", err)
	}
	if got, found, _ := cache.Get(t.Context(), "es"); !found || len(got) != 2 {
		t.Fatalf("tras renovar se lee la lista válida: %v", got)
	}
}

func TestRedisGenreCache_OnlyOneProcessGetsThePermitAndItIsReleased(t *testing.T) {
	client, prefix := newRedisForTest(t)
	first := newRedisGenreCacheWithPrefix(client, prefix)
	second := newRedisGenreCacheWithPrefix(client, prefix) // otro "proceso"

	release, acquired, err := first.Lock(t.Context(), "es")
	if err != nil || !acquired {
		t.Fatalf("el primero debe obtener el permiso: %v %v", acquired, err)
	}
	if ttl := client.TTL(t.Context(), prefix+":es:lock").Val(); ttl <= 0 || ttl > genresRefreshLockTTL {
		t.Fatalf("el permiso debe vencer solo (TTL %v)", ttl)
	}
	if _, acquired, _ := second.Lock(t.Context(), "es"); acquired {
		t.Fatal("mientras el primero lo tiene, el segundo no puede obtenerlo")
	}
	if _, acquired, _ := second.Lock(t.Context(), "en"); !acquired {
		t.Fatal("el permiso es por idioma: 'en' está libre")
	}

	release()

	if _, acquired, _ := second.Lock(t.Context(), "es"); !acquired {
		t.Fatal("liberado el permiso, el segundo puede obtenerlo")
	}
}

func TestRedisGenreCache_ReleasingAnExpiredPermitDoesNotStealTheNewOwnersPermit(t *testing.T) {
	client, prefix := newRedisForTest(t)
	first := newRedisGenreCacheWithPrefix(client, prefix)
	second := newRedisGenreCacheWithPrefix(client, prefix)
	releaseFirst, _, _ := first.Lock(t.Context(), "es")

	client.Del(t.Context(), prefix+":es:lock") // el permiso del primero "venció"
	_, acquired, _ := second.Lock(t.Context(), "es")
	if !acquired {
		t.Fatal("el segundo debe poder tomar el permiso vencido")
	}

	releaseFirst() // el primero libera tarde: no debe borrar el del segundo

	if client.Exists(t.Context(), prefix+":es:lock").Val() != 1 {
		t.Fatal("liberar un permiso ajeno vencido no debe quitar el permiso del nuevo dueño")
	}
}

// El mismo escenario que en producción: la API y el worker son procesos distintos
// (dos Service con su propio proveedor) sobre el mismo Redis.
func TestRedisGenreCache_APIAndWorkerShareTheListThroughRealRedis(t *testing.T) {
	client, prefix := newRedisForTest(t)
	apiProvider, workerProvider := newCountingProvider(testGenres...), newCountingProvider(Genre{ID: 1, Name: "no debe usarse"})
	api := NewService(apiProvider).WithGenreCache(newRedisGenreCacheWithPrefix(client, prefix))
	worker := NewService(workerProvider).WithGenreCache(newRedisGenreCacheWithPrefix(client, prefix))

	if _, err := api.Genres(t.Context(), "es"); err != nil {
		t.Fatalf("error inesperado en la API: %v", err)
	}
	got, err := worker.Genres(t.Context(), "es")

	if err != nil || len(got) != 2 || got[0].Name != "Acción" {
		t.Fatalf("el worker debe recibir la lista que guardó la API: %v, %v", got, err)
	}
	if apiProvider.calls.Load() != 1 || workerProvider.calls.Load() != 0 {
		t.Fatalf("una sola consulta a TMDB: api=%d worker=%d", apiProvider.calls.Load(), workerProvider.calls.Load())
	}
}

func TestRedisGenreCache_ConcurrentProcessesOnRealRedisCallTMDBOnce(t *testing.T) {
	client, prefix := newRedisForTest(t)
	slow := newCountingProvider(testGenres...)
	slow.gate = make(chan struct{})
	other := newCountingProvider(testGenres...)
	a := NewService(slow).WithGenreCache(newRedisGenreCacheWithPrefix(client, prefix))
	b := NewService(other).WithGenreCache(newRedisGenreCacheWithPrefix(client, prefix))
	a.lockPoll, b.lockPoll = 10*time.Millisecond, 10*time.Millisecond

	done := make(chan struct{}, 2)
	go func() { a.Genres(t.Context(), "es"); done <- struct{}{} }()
	for slow.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	go func() { b.Genres(t.Context(), "es"); done <- struct{}{} }()
	time.Sleep(80 * time.Millisecond)
	close(slow.gate)
	<-done
	<-done

	if slow.calls.Load()+other.calls.Load() != 1 {
		t.Fatalf("dos procesos simultáneos deben hacer UNA sola llamada a TMDB: %d + %d", slow.calls.Load(), other.calls.Load())
	}
}

func TestRedisGenreCache_RedisDownFallsBackToTMDBWithoutFailing(t *testing.T) {
	_, prefix := newRedisForTest(t) // solo para respetar el skip sin Redis
	dead := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 100 * time.Millisecond, MaxRetries: -1})
	defer dead.Close()
	provider := newCountingProvider(testGenres...)
	svc := NewService(provider).WithGenreCache(newRedisGenreCacheWithPrefix(dead, prefix))

	genres, err := svc.Genres(t.Context(), "es")

	if err != nil || len(genres) != 2 || provider.calls.Load() != 1 {
		t.Fatalf("con Redis inalcanzable se sigue con TMDB: %v, %v, llamadas=%d", genres, err, provider.calls.Load())
	}
}
