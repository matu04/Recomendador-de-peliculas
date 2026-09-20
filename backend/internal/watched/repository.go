package watched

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

// Upsert marca la película como vista y actualiza el snapshot. Un rating nil no
// toca la puntuación existente (volver a marcar como vista no la borra); uno
// informado la crea o la reemplaza en la misma fila.
func (r *Repository) Upsert(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string, rating *int) (Watch, error) {
	var w Watch
	err := r.pool.QueryRow(ctx,
		`INSERT INTO movie_watches (user_id, tmdb_movie_id, title, poster_path, rating)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (user_id, tmdb_movie_id)
		 DO UPDATE SET title = EXCLUDED.title,
		               poster_path = EXCLUDED.poster_path,
		               rating = COALESCE(EXCLUDED.rating, movie_watches.rating),
		               updated_at = now()
		 RETURNING `+watchColumns,
		userID, tmdbMovieID, title, posterPath, rating,
	).Scan(scanTargets(&w)...)
	if err != nil {
		return Watch{}, err
	}
	return w, nil
}

// Delete quita la película de vistas; su puntuación se va con la fila. Es
// idempotente: que no exista no es un error.
func (r *Repository) Delete(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM movie_watches WHERE user_id = $1 AND tmdb_movie_id = $2`,
		userID, tmdbMovieID,
	)
	return err
}

// ClearRating quita solo la puntuación: la película sigue vista. Idempotente.
func (r *Repository) ClearRating(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE movie_watches SET rating = NULL, updated_at = now()
		 WHERE user_id = $1 AND tmdb_movie_id = $2 AND rating IS NOT NULL`,
		userID, tmdbMovieID,
	)
	return err
}

// ListByUser devuelve las vistas del usuario, de la más reciente a la más antigua.
func (r *Repository) ListByUser(ctx context.Context, userID uuid.UUID) ([]Watch, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+watchColumns+`
		 FROM movie_watches
		 WHERE user_id = $1
		 ORDER BY updated_at DESC, id DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]Watch, 0)
	for rows.Next() {
		var w Watch
		if err := rows.Scan(scanTargets(&w)...); err != nil {
			return nil, err
		}
		result = append(result, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

const watchColumns = `tmdb_movie_id, title, poster_path, rating::int, created_at, updated_at`

func scanTargets(w *Watch) []any {
	return []any{&w.TMDBMovieID, &w.Title, &w.PosterPath, &w.Rating, &w.CreatedAt, &w.UpdatedAt}
}
