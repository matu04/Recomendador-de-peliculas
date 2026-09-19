package movies

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	// genresSharedTTL es cuánto vive la lista de géneros en la caché compartida.
	// Los géneros casi nunca cambian: como mucho una consulta a TMDB por día e idioma
	// para TODOS los procesos (API y worker).
	genresSharedTTL = 24 * time.Hour

	// genresRefreshLockTTL acota cuánto puede quedar tomado el permiso de renovar si
	// el proceso que lo tomó muere. Debe ser mayor que el timeout de TMDB (5 s).
	genresRefreshLockTTL = 15 * time.Second

	// genresLockWait y genresLockPoll: quien no consigue el permiso espera hasta
	// genresLockWait a que otro proceso deje la lista en la caché, consultando cada
	// genresLockPoll. Si no aparece a tiempo, sigue por su cuenta.
	genresLockWait = 3 * time.Second
	genresLockPoll = 100 * time.Millisecond

	genresKeyPrefix = "movies:genres"
)

// GenreCache es la caché de géneros COMPARTIDA entre procesos. Se define en el
// paquete consumidor para poder testear Service sin Redis; *RedisGenreCache la
// satisface. Todos sus errores son "blandos": Service los registra y sigue con
// TMDB, nunca fallan una petición por culpa de la caché.
type GenreCache interface {
	// Get devuelve la lista del idioma, o found=false si no está (o está corrupta).
	Get(ctx context.Context, language string) (genres []Genre, found bool, err error)
	// Set guarda la lista del idioma con su expiración (genresSharedTTL).
	Set(ctx context.Context, language string, genres []Genre) error
	// Lock intenta obtener el permiso exclusivo de renovar la lista de ese idioma.
	// Si acquired es true, release lo devuelve; el permiso vence solo a los
	// genresRefreshLockTTL, así que un proceso caído no lo bloquea para siempre.
	Lock(ctx context.Context, language string) (release func(), acquired bool, err error)
}

// RedisGenreCache implementa GenreCache sobre el Redis que ya usa el proyecto
// (mismo cliente que la cola). Las claves llevan el idioma:
//
//	movies:genres:<idioma>        JSON con la lista, con expiración de 24 h
//	movies:genres:<idioma>:lock   permiso de renovación, con expiración de 15 s
type RedisGenreCache struct {
	client *redis.Client
	prefix string
}

func NewRedisGenreCache(client *redis.Client) *RedisGenreCache {
	return newRedisGenreCacheWithPrefix(client, genresKeyPrefix)
}

// newRedisGenreCacheWithPrefix permite a los tests usar claves propias y no
// tocar las de producción.
func newRedisGenreCacheWithPrefix(client *redis.Client, prefix string) *RedisGenreCache {
	return &RedisGenreCache{client: client, prefix: prefix}
}

func (c *RedisGenreCache) key(language string) string { return c.prefix + ":" + language }

func (c *RedisGenreCache) Get(ctx context.Context, language string) ([]Genre, bool, error) {
	raw, err := c.client.Get(ctx, c.key(language)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var genres []Genre
	if err := json.Unmarshal(raw, &genres); err != nil {
		// Contenido inválido: se trata como ausente y se sobrescribe al renovar.
		log.Printf("caché de géneros (%s) con contenido inválido, se ignora: %v", language, err)
		return nil, false, nil
	}
	return genres, true, nil
}

func (c *RedisGenreCache) Set(ctx context.Context, language string, genres []Genre) error {
	raw, err := json.Marshal(genres)
	if err != nil {
		return err
	}
	return c.client.Set(ctx, c.key(language), raw, genresSharedTTL).Err()
}

// releaseScript borra el permiso SOLO si sigue siendo nuestro (token igual): si
// venció y otro proceso lo tomó, no se lo quitamos.
var releaseScript = redis.NewScript(`if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) end return 0`)

func (c *RedisGenreCache) Lock(ctx context.Context, language string) (func(), bool, error) {
	key := c.key(language) + ":lock"
	token := uuid.NewString()
	ok, err := c.client.SetNX(ctx, key, token, genresRefreshLockTTL).Result()
	if err != nil || !ok {
		return nil, false, err
	}
	release := func() {
		// Contexto propio: liberar debe funcionar aunque el de la petición ya terminó.
		releaseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := releaseScript.Run(releaseCtx, c.client, []string{key}, token).Err(); err != nil {
			log.Printf("no se pudo liberar el permiso de renovación de géneros (%s): %v", language, err)
		}
	}
	return release, true, nil
}
