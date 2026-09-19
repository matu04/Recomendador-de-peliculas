package profile

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// GetPreferences devuelve las preferencias del usuario. found=false si todavía
// no las guardó (no es un error: el onboarding sigue pendiente).
func (r *Repository) GetPreferences(ctx context.Context, userID uuid.UUID) (prefs Preferences, found bool, err error) {
	var favorite, avoided []int32
	err = r.pool.QueryRow(ctx,
		`SELECT favorite_genre_ids, avoided_genre_ids, taste_description, updated_at
		 FROM user_preferences WHERE user_id = $1`,
		userID,
	).Scan(&favorite, &avoided, &prefs.TasteDescription, &prefs.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Preferences{}, false, nil
		}
		return Preferences{}, false, err
	}
	prefs.FavoriteGenreIDs = toInts(favorite)
	prefs.AvoidedGenreIDs = toInts(avoided)
	return prefs, true, nil
}

// SavePreferences crea o reemplaza por completo las preferencias del usuario.
func (r *Repository) SavePreferences(ctx context.Context, userID uuid.UUID, prefs Preferences) (Preferences, error) {
	var favorite, avoided []int32
	saved := Preferences{}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO user_preferences (user_id, favorite_genre_ids, avoided_genre_ids, taste_description)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (user_id) DO UPDATE SET
		     favorite_genre_ids = EXCLUDED.favorite_genre_ids,
		     avoided_genre_ids  = EXCLUDED.avoided_genre_ids,
		     taste_description  = EXCLUDED.taste_description,
		     updated_at         = now()
		 RETURNING favorite_genre_ids, avoided_genre_ids, taste_description, updated_at`,
		userID, toInt32s(prefs.FavoriteGenreIDs), toInt32s(prefs.AvoidedGenreIDs), prefs.TasteDescription,
	).Scan(&favorite, &avoided, &saved.TasteDescription, &saved.UpdatedAt)
	if err != nil {
		return Preferences{}, err
	}
	saved.FavoriteGenreIDs = toInts(favorite)
	saved.AvoidedGenreIDs = toInts(avoided)
	return saved, nil
}

func toInt32s(ids []int) []int32 {
	result := make([]int32, len(ids))
	for i, id := range ids {
		result[i] = int32(id)
	}
	return result
}

func toInts(ids []int32) []int {
	result := make([]int, len(ids))
	for i, id := range ids {
		result[i] = int(id)
	}
	return result
}
