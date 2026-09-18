package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"backend/internal/recommendations"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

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

	repo := recommendations.NewRepository(pool)
	queue := recommendations.NewRedisQueue(rdb)
	processor := recommendations.NewProcessor(repo, queue)

	log.Println("worker escuchando recommendations:pending")
	processor.Run(ctx)
	log.Println("worker detenido")
}
