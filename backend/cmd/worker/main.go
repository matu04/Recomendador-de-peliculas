package main

import (
	"context"
	"log"
	"os/signal"
	"sync"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"backend/internal/interests"
	"backend/internal/likes"
	"backend/internal/movies"
	"backend/internal/profile"
	"backend/internal/recommendations"
	"backend/internal/watched"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Sin estas credenciales toda solicitud terminaría en FAILED (401 definitivo
	// de un proveedor), así que se falla al arrancar con un mensaje claro.
	tmdbToken := tmdbAccessToken()
	if tmdbToken == "" {
		log.Fatal("TMDB_ACCESS_TOKEN es obligatoria para el worker")
	}
	groqKey := groqAPIKey()
	if groqKey == "" {
		log.Fatal("GROQ_API_KEY es obligatoria para el worker")
	}
	// Burst 1: como máximo una llamada a Groq de golpe; el resto se espacia.
	// Cada valor se lee una sola vez: si es inválido, la advertencia sale una vez.
	ratePerMinute := groqRatePerMinute()
	attempts := maxAttempts()
	model := groqModel()
	limiter, err := recommendations.NewTokenBucket(ratePerMinute, 1)
	if err != nil {
		log.Fatalf("configuración inválida del rate limiter: %v", err)
	}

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

	tmdb := movies.NewTMDBProvider(tmdbToken)
	if base := customBaseURL("TMDB_BASE_URL"); base != "" {
		tmdb = movies.NewTMDBProviderWithBaseURL(tmdbToken, base)
	}
	var groq = recommendations.NewGroqProvider(groqKey, model)
	if base := customBaseURL("GROQ_BASE_URL"); base != "" {
		groq = recommendations.NewGroqProviderWithBaseURL(groqKey, model, base)
	}
	recommendationRepo := recommendations.NewRepository(pool)
	processor := recommendations.NewProcessor(recommendations.ProcessorDeps{
		Repo:        recommendationRepo,
		Queue:       recommendations.NewRedisQueue(rdb),
		Likes:       likes.NewRepository(pool),
		Watched:     watched.NewRepository(pool),
		Interests:   interests.NewRepository(pool),
		Feedback:    recommendationRepo,
		Recommended: recommendationRepo,
		Preferences: profile.NewRepository(pool),
		Genres:      movies.NewService(tmdb).WithGenreCache(movies.NewRedisGenreCache(rdb)),
		Suggester:   groq,
		Resolver:    recommendations.NewResolver(tmdb),
		Limiter:     limiter,
		MaxAttempts: attempts,
	})

	// Las traducciones de explicaciones corren en su propia goroutine, pero comparten
	// el rate limiter: en conjunto nunca superan el límite configurado para Groq.
	translations := recommendations.NewTranslationProcessor(
		recommendationRepo, recommendations.NewTranslationQueue(rdb), groq, limiter, attempts)
	var translationsDone sync.WaitGroup
	translationsDone.Add(1)
	go func() {
		defer translationsDone.Done()
		translations.Run(ctx)
	}()

	log.Printf("worker escuchando recommendations:pending (modelo=%s, groq=%d/min, intentos=%d)",
		model, ratePerMinute, attempts)
	processor.Run(ctx)
	translationsDone.Wait()
	log.Println("worker detenido")
}
