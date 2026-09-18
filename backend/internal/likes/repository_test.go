//go:build integration

package likes

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/users"
)

func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL no está seteada, se salta el test de integración")
	}

	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("error creando pool de test: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// createTestUser inserta un usuario real para satisfacer la FK de
// movie_likes.user_id, usando el mismo repositorio que usa auth.
func createTestUser(t *testing.T, pool *pgxpool.Pool, username string) uuid.UUID {
	t.Helper()
	repo := users.NewRepository(pool)
	u, err := repo.Create(context.Background(), username, "hash-de-prueba")
	if err != nil {
		t.Fatalf("no se pudo crear usuario de prueba: %v", err)
	}
	return u.ID
}

func TestRepository_Upsert_CreatesLike(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "likes_create_"+t.Name())

	poster := "/poster.jpg"
	like, err := repo.Upsert(context.Background(), userID, 603, "The Matrix", &poster)
	if err != nil {
		t.Fatalf("Upsert falló: %v", err)
	}
	if like.TMDBMovieID != 603 || like.Title != "The Matrix" {
		t.Fatalf("like inesperado: %+v", like)
	}
	if like.PosterPath == nil || *like.PosterPath != "/poster.jpg" {
		t.Fatalf("poster_path esperado '/poster.jpg', fue %v", like.PosterPath)
	}
}

func TestRepository_Upsert_NullPosterPath(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "likes_null_poster_"+t.Name())

	like, err := repo.Upsert(context.Background(), userID, 603, "The Matrix", nil)
	if err != nil {
		t.Fatalf("Upsert falló: %v", err)
	}
	if like.PosterPath != nil {
		t.Fatalf("se esperaba poster_path nil, fue %v", *like.PosterPath)
	}

	var posterPath *string
	err = pool.QueryRow(context.Background(),
		`SELECT poster_path FROM movie_likes WHERE user_id = $1 AND tmdb_movie_id = $2`,
		userID, 603,
	).Scan(&posterPath)
	if err != nil {
		t.Fatalf("no se pudo verificar poster_path en la DB: %v", err)
	}
	if posterPath != nil {
		t.Fatalf("se esperaba NULL en la base, fue %q", *posterPath)
	}
}

func TestRepository_Upsert_SecondCallUpdatesSnapshotWithoutDuplicating(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "likes_upsert_"+t.Name())
	ctx := context.Background()

	firstPoster := "/first.jpg"
	if _, err := repo.Upsert(ctx, userID, 603, "The Matrix", &firstPoster); err != nil {
		t.Fatalf("primer Upsert falló: %v", err)
	}

	secondPoster := "/second.jpg"
	updated, err := repo.Upsert(ctx, userID, 603, "The Matrix Reloaded", &secondPoster)
	if err != nil {
		t.Fatalf("segundo Upsert falló: %v", err)
	}
	if updated.Title != "The Matrix Reloaded" || updated.PosterPath == nil || *updated.PosterPath != "/second.jpg" {
		t.Fatalf("snapshot no se actualizó correctamente: %+v", updated)
	}

	var count int
	err = pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM movie_likes WHERE user_id = $1 AND tmdb_movie_id = $2`,
		userID, 603,
	).Scan(&count)
	if err != nil {
		t.Fatalf("no se pudo contar likes: %v", err)
	}
	if count != 1 {
		t.Fatalf("se esperaba un único registro (upsert), hay %d", count)
	}
}

func TestRepository_Delete_ExistingLike(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "likes_delete_"+t.Name())
	ctx := context.Background()

	if _, err := repo.Upsert(ctx, userID, 603, "The Matrix", nil); err != nil {
		t.Fatalf("Upsert falló: %v", err)
	}

	if err := repo.Delete(ctx, userID, 603); err != nil {
		t.Fatalf("Delete falló: %v", err)
	}

	list, err := repo.ListByUser(ctx, userID)
	if err != nil {
		t.Fatalf("ListByUser falló: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("se esperaba lista vacía tras Delete, hay %d", len(list))
	}
}

func TestRepository_Delete_NonExistingLike_NoError(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "likes_delete_missing_"+t.Name())

	if err := repo.Delete(context.Background(), userID, 999999); err != nil {
		t.Fatalf("Delete de un like inexistente no debería fallar: %v", err)
	}
}

func TestRepository_ListByUser_MultipleLikesOrderedByCreatedAtDesc(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "likes_list_"+t.Name())
	ctx := context.Background()

	if _, err := repo.Upsert(ctx, userID, 1, "Primera", nil); err != nil {
		t.Fatalf("Upsert 1 falló: %v", err)
	}
	if _, err := repo.Upsert(ctx, userID, 2, "Segunda", nil); err != nil {
		t.Fatalf("Upsert 2 falló: %v", err)
	}
	if _, err := repo.Upsert(ctx, userID, 3, "Tercera", nil); err != nil {
		t.Fatalf("Upsert 3 falló: %v", err)
	}

	list, err := repo.ListByUser(ctx, userID)
	if err != nil {
		t.Fatalf("ListByUser falló: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("se esperaban 3 likes, hay %d", len(list))
	}
	// created_at puede empatar (misma transacción muy rápida); el
	// desempate por id DESC garantiza que el último insertado va primero.
	if list[0].TMDBMovieID != 3 {
		t.Fatalf("se esperaba que el último insertado (id 3) aparezca primero, fue %d", list[0].TMDBMovieID)
	}
}

func TestRepository_UserIsolation(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	userA := createTestUser(t, pool, "likes_isolation_a_"+t.Name())
	userB := createTestUser(t, pool, "likes_isolation_b_"+t.Name())

	if _, err := repo.Upsert(ctx, userA, 603, "The Matrix", nil); err != nil {
		t.Fatalf("Upsert de A falló: %v", err)
	}

	listB, err := repo.ListByUser(ctx, userB)
	if err != nil {
		t.Fatalf("ListByUser de B falló: %v", err)
	}
	if len(listB) != 0 {
		t.Fatalf("B no debería ver likes de A, vio %d", len(listB))
	}

	// B intenta borrar el like de A: no debe afectarlo (mismo criterio de
	// idempotencia: Delete no falla, pero tampoco borra lo que no es suyo).
	if err := repo.Delete(ctx, userB, 603); err != nil {
		t.Fatalf("Delete de B no debería fallar: %v", err)
	}

	listA, err := repo.ListByUser(ctx, userA)
	if err != nil {
		t.Fatalf("ListByUser de A falló: %v", err)
	}
	if len(listA) != 1 {
		t.Fatalf("el like de A debería seguir existiendo tras el intento de borrado de B, quedaron %d", len(listA))
	}
}

func TestRepository_Upsert_TwoUsersCanLikeSameMovie(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	userA := createTestUser(t, pool, "likes_same_movie_a_"+t.Name())
	userB := createTestUser(t, pool, "likes_same_movie_b_"+t.Name())

	if _, err := repo.Upsert(ctx, userA, 603, "The Matrix", nil); err != nil {
		t.Fatalf("Upsert de A falló: %v", err)
	}
	if _, err := repo.Upsert(ctx, userB, 603, "The Matrix", nil); err != nil {
		t.Fatalf("Upsert de B falló: %v", err)
	}

	listA, _ := repo.ListByUser(ctx, userA)
	listB, _ := repo.ListByUser(ctx, userB)
	if len(listA) != 1 || len(listB) != 1 {
		t.Fatalf("ambos usuarios deberían poder likear la misma película de forma independiente: A=%d B=%d", len(listA), len(listB))
	}
}

func TestRepository_OnDeleteCascade(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	userID := createTestUser(t, pool, "likes_cascade_"+t.Name())
	if _, err := repo.Upsert(ctx, userID, 603, "The Matrix", nil); err != nil {
		t.Fatalf("Upsert falló: %v", err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
		t.Fatalf("no se pudo borrar el usuario de prueba: %v", err)
	}

	var count int
	err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM movie_likes WHERE user_id = $1`, userID).Scan(&count)
	if err != nil {
		t.Fatalf("no se pudo contar likes tras el borrado del usuario: %v", err)
	}
	if count != 0 {
		t.Fatalf("se esperaba que ON DELETE CASCADE borre los likes, quedaron %d", count)
	}
}
