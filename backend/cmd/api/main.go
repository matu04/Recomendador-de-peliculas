package main

import (
	"context"
	"log"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, postgresDSN())
	if err != nil {
		log.Fatalf("error creando pool de PostgreSQL: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("no se pudo conectar a PostgreSQL: %v", err)
	}

	rdb := redis.NewClient(&redis.Options{
		Addr: redisAddr(),
		DB:   redisDB(),
	})
	defer rdb.Close()

	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("no se pudo conectar a Redis: %v", err)
	}

	pingRedis := func(ctx context.Context) error {
		return rdb.Ping(ctx).Err()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", newHealthHandler(pool.Ping, pingRedis))

	addr := ":" + port()
	log.Printf("api escuchando en %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
