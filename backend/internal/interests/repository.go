package interests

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

// Upsert marca la película como de interés y actualiza el snapshot. Conserva la
// fecha original (created_at), así el orden de la lista no cambia al repetir la
// acción.
//
// Además retira el "No me interesa" que el usuario hubiera dado antes a esa
// película en una recomendación: la señal explícita más reciente prevalece y
// ambas no pueden convivir (la película quedaría excluida de las
// recomendaciones por una opinión que el usuario ya cambió). Solo se toca el
// feedback negativo de películas propias; el positivo no se modifica.
func (r *Repository) Upsert(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Interest, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Interest{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // tras Commit es un no-op

	var i Interest
	err = tx.QueryRow(ctx,
		`INSERT INTO movie_interests (user_id, tmdb_movie_id, title, poster_path)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (user_id, tmdb_movie_id)
		 DO UPDATE SET title = EXCLUDED.title, poster_path = EXCLUDED.poster_path
		 RETURNING tmdb_movie_id, title, poster_path, created_at`,
		userID, tmdbMovieID, title, posterPath,
	).Scan(&i.TMDBMovieID, &i.Title, &i.PosterPath, &i.CreatedAt)
	if err != nil {
		return Interest{}, err
	}

	_, err = tx.Exec(ctx,
		`DELETE FROM recommendation_feedback fb
		 USING recommendations rec, recommendation_requests req
		 WHERE fb.recommendation_id = rec.id AND rec.request_id = req.id
		   AND req.user_id = $1 AND rec.tmdb_movie_id = $2 AND NOT fb.is_positive`,
		userID, tmdbMovieID,
	)
	if err != nil {
		return Interest{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Interest{}, err
	}
	return i, nil
}

// Delete quita la película de "Me interesa". Es idempotente. No modifica el
// feedback de las recomendaciones: es el historial de lo que opinó en su momento.
func (r *Repository) Delete(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM movie_interests WHERE user_id = $1 AND tmdb_movie_id = $2`,
		userID, tmdbMovieID,
	)
	return err
}

// ListByUser devuelve la colección de la más reciente a la más antigua. El
// desempate por id fija un orden total: la paginación no salta elementos.
func (r *Repository) ListByUser(ctx context.Context, userID uuid.UUID) ([]Interest, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT tmdb_movie_id, title, poster_path, created_at
		 FROM movie_interests
		 WHERE user_id = $1
		 ORDER BY created_at DESC, id DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]Interest, 0)
	for rows.Next() {
		var i Interest
		if err := rows.Scan(&i.TMDBMovieID, &i.Title, &i.PosterPath, &i.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, i)
	}
	return result, rows.Err()
}
