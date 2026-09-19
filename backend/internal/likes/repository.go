package likes

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Upsert crea el like o, si el usuario ya había likeado esa película,
// actualiza el snapshot (title/poster_path) al valor recibido.
func (r *Repository) Upsert(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Like, error) {
	var l Like
	err := r.pool.QueryRow(ctx,
		`INSERT INTO movie_likes (user_id, tmdb_movie_id, title, poster_path)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (user_id, tmdb_movie_id)
		 DO UPDATE SET title = EXCLUDED.title, poster_path = EXCLUDED.poster_path
		 RETURNING tmdb_movie_id, title, poster_path, created_at`,
		userID, tmdbMovieID, title, posterPath,
	).Scan(&l.TMDBMovieID, &l.Title, &l.PosterPath, &l.CreatedAt)
	if err != nil {
		return Like{}, err
	}
	return l, nil
}

// Delete quita el like si existe. No es un error que no exista: el
// caller (Service) trata esta operación como idempotente.
func (r *Repository) Delete(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM movie_likes WHERE user_id = $1 AND tmdb_movie_id = $2`,
		userID, tmdbMovieID,
	)
	return err
}

func (r *Repository) CountByUser(ctx context.Context, userID uuid.UUID) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx,
		`SELECT count(*) FROM movie_likes WHERE user_id = $1`,
		userID,
	).Scan(&count)
	return count, err
}

func (r *Repository) ListByUser(ctx context.Context, userID uuid.UUID) ([]Like, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT tmdb_movie_id, title, poster_path, created_at
		 FROM movie_likes
		 WHERE user_id = $1
		 ORDER BY created_at DESC, id DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]Like, 0)
	for rows.Next() {
		var l Like
		if err := rows.Scan(&l.TMDBMovieID, &l.Title, &l.PosterPath, &l.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
