package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"backend/internal/auth"
	"backend/internal/interests"
	"backend/internal/likes"
	"backend/internal/movies"
	"backend/internal/profile"
	"backend/internal/recommendations"
	"backend/internal/users"
	"backend/internal/watched"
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

	secret := jwtSecret()
	if secret == "" {
		log.Fatal("JWT_SECRET no está configurada")
	}
	ttl := time.Duration(jwtExpirationMinutes()) * time.Minute

	tmdbToken := tmdbAccessToken()
	if tmdbToken == "" {
		log.Fatal("TMDB_ACCESS_TOKEN no está configurada")
	}

	userRepo := users.NewRepository(pool)
	authService := auth.NewService(userRepo, []byte(secret), ttl)

	moviesProvider := movies.NewTMDBProvider(tmdbToken)
	if base := customBaseURL("TMDB_BASE_URL"); base != "" {
		moviesProvider = movies.NewTMDBProviderWithBaseURL(tmdbToken, base)
	}
	// La lista de géneros se comparte con el worker a través de Redis.
	moviesService := movies.NewService(moviesProvider).WithGenreCache(movies.NewRedisGenreCache(rdb))

	likeRepo := likes.NewRepository(pool)
	likeService := likes.NewService(likeRepo)

	watchedService := watched.NewService(watched.NewRepository(pool))

	interestService := interests.NewService(interests.NewRepository(pool))

	recommendationRepo := recommendations.NewRepository(pool)
	recommendationQueue := recommendations.NewRedisQueue(rdb)
	recommendationService := recommendations.NewService(
		recommendationRepo, recommendationQueue, likeService, likes.MinFavoritesForRecommendation).
		WithTranslations(recommendationRepo, recommendations.NewTranslationQueue(rdb))

	// Las fotos de perfil viven en un volumen local (nunca en PostgreSQL).
	avatarStore, err := profile.NewAvatarStore(avatarDir())
	if err != nil {
		log.Fatalf("no se pudo preparar el almacenamiento de fotos de perfil: %v", err)
	}
	profileService := profile.NewService(
		userRepo, profile.NewRepository(pool), likeService, likes.MinFavoritesForRecommendation).
		WithAvatars(avatarStore)

	requireAuth := auth.RequireAuth([]byte(secret))

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", newHealthHandler(pool.Ping, pingRedis))
	mux.HandleFunc("POST /api/v1/auth/register", auth.RegisterHandler(authService))
	mux.HandleFunc("POST /api/v1/auth/login", auth.LoginHandler(authService))
	mux.Handle("GET /api/v1/movies/popular", requireAuth(movies.PopularHandler(moviesService)))
	mux.Handle("GET /api/v1/movies/search", requireAuth(movies.SearchHandler(moviesService)))
	mux.Handle("GET /api/v1/movies/genres", requireAuth(movies.GenresHandler(moviesService)))
	mux.Handle("GET /api/v1/movies/{id}", requireAuth(movies.DetailHandler(moviesService)))
	mux.Handle("GET /api/v1/movies/{id}/poster", requireAuth(movies.PosterHandler(moviesService)))
	mux.Handle("GET /api/v1/me", requireAuth(profile.MeHandler(profileService)))
	mux.Handle("GET /api/v1/me/preferences", requireAuth(profile.GetPreferencesHandler(profileService)))
	mux.Handle("PUT /api/v1/me/profile", requireAuth(profile.PutProfileHandler(profileService)))
	mux.Handle("GET /api/v1/me/avatar", requireAuth(profile.GetAvatarHandler(profileService)))
	mux.Handle("PUT /api/v1/me/avatar", requireAuth(profile.PutAvatarHandler(profileService)))
	mux.Handle("DELETE /api/v1/me/avatar", requireAuth(profile.DeleteAvatarHandler(profileService)))
	mux.Handle("PUT /api/v1/me/preferences", requireAuth(profile.PutPreferencesHandler(profileService)))
	mux.Handle("PUT /api/v1/likes/{tmdb_movie_id}", requireAuth(likes.LikeHandler(likeService)))
	mux.Handle("DELETE /api/v1/likes/{tmdb_movie_id}", requireAuth(likes.UnlikeHandler(likeService)))
	mux.Handle("GET /api/v1/likes", requireAuth(likes.ListLikesHandler(likeService)))
	mux.Handle("GET /api/v1/watched", requireAuth(watched.ListHandler(watchedService)))
	mux.Handle("PUT /api/v1/watched/{tmdb_movie_id}", requireAuth(watched.MarkWatchedHandler(watchedService)))
	mux.Handle("DELETE /api/v1/watched/{tmdb_movie_id}", requireAuth(watched.UnwatchHandler(watchedService)))
	mux.Handle("DELETE /api/v1/watched/{tmdb_movie_id}/rating", requireAuth(watched.ClearRatingHandler(watchedService)))
	mux.Handle("GET /api/v1/interests", requireAuth(interests.ListHandler(interestService)))
	mux.Handle("PUT /api/v1/interests/{tmdb_movie_id}", requireAuth(interests.AddHandler(interestService)))
	mux.Handle("DELETE /api/v1/interests/{tmdb_movie_id}", requireAuth(interests.RemoveHandler(interestService)))
	mux.Handle("PUT /api/v1/recommendations/{request_id}/feedback", requireAuth(recommendations.SetFeedbackHandler(recommendationService)))
	mux.Handle("DELETE /api/v1/recommendations/{request_id}/feedback", requireAuth(recommendations.ClearFeedbackHandler(recommendationService)))
	mux.Handle("POST /api/v1/recommendations", requireAuth(recommendations.CreateRequestHandler(recommendationService)))
	mux.Handle("GET /api/v1/recommendations", requireAuth(recommendations.ListRequestsHandler(recommendationService)))
	mux.Handle("GET /api/v1/recommendations/{request_id}", requireAuth(recommendations.GetRequestHandler(recommendationService)))

	addr := ":" + port()
	log.Printf("api escuchando en %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
