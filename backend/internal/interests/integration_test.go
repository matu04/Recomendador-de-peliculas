//go:build integration

package interests

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/likes"
	"backend/internal/users"
	"backend/internal/watched"
)

// PostgreSQL REAL (TEST_DATABASE_URL); se saltan sin ella.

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

func createTestUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	u, err := users.NewRepository(pool).Create(context.Background(), "interest_"+uuid.NewString()[:8], "hash-de-prueba")
	if err != nil {
		t.Fatalf("no se pudo crear usuario de prueba: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	return u.ID
}

func ids(list []Interest) []int {
	out := make([]int, 0, len(list))
	for _, i := range list {
		out = append(out, i.TMDBMovieID)
	}
	return out
}

func TestRepository_AddIsIdempotentAndKeepsTheOriginalOrder(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	user := createTestUser(t, pool)

	for _, id := range []int{1, 2, 3} {
		if _, err := repo.Upsert(t.Context(), user, id, "Película", nil); err != nil {
			t.Fatalf("Upsert: %v", err)
		}
	}
	// Repetir la acción sobre la primera no la mueve ni la duplica.
	if _, err := repo.Upsert(t.Context(), user, 1, "Película (título nuevo)", nil); err != nil {
		t.Fatalf("Upsert repetido: %v", err)
	}

	list, err := repo.ListByUser(t.Context(), user)
	if err != nil {
		t.Fatalf("ListByUser: %v", err)
	}
	got := ids(list)
	if len(got) != 3 || got[0] != 3 || got[1] != 2 || got[2] != 1 {
		t.Fatalf("orden esperado más reciente primero [3 2 1], fue %v", got)
	}
	if list[2].Title != "Película (título nuevo)" {
		t.Fatalf("el snapshot debe actualizarse: %+v", list[2])
	}
}

func TestRepository_RemoveIsIdempotentAndOnlyAffectsTheUser(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	a, b := createTestUser(t, pool), createTestUser(t, pool)
	_, _ = repo.Upsert(t.Context(), a, 603, "The Matrix", nil)
	_, _ = repo.Upsert(t.Context(), b, 603, "The Matrix", nil)

	if err := repo.Delete(t.Context(), a, 603); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := repo.Delete(t.Context(), a, 603); err != nil {
		t.Fatalf("borrar dos veces no es un error: %v", err)
	}
	if list, _ := repo.ListByUser(t.Context(), a); len(list) != 0 {
		t.Fatalf("a no debe conservar nada: %v", ids(list))
	}
	if list, _ := repo.ListByUser(t.Context(), b); len(list) != 1 {
		t.Fatalf("la colección de b no debe cambiar: %v", ids(list))
	}
}

// "Me interesa", favorita y vista son categorías independientes: una película
// puede estar en varias y quitar una no toca las otras.
func TestRepository_IsIndependentOfFavoritesAndWatched(t *testing.T) {
	pool := newTestPool(t)
	user := createTestUser(t, pool)
	repo := NewRepository(pool)
	likeRepo, watchRepo := likes.NewRepository(pool), watched.NewRepository(pool)

	if _, err := likeRepo.Upsert(t.Context(), user, 603, "The Matrix", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := watchRepo.Upsert(t.Context(), user, 603, "The Matrix", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Upsert(t.Context(), user, 603, "The Matrix", nil); err != nil {
		t.Fatal(err)
	}
	// Marcar interés no altera las otras dos colecciones.
	if l, _ := likeRepo.ListByUser(t.Context(), user); len(l) != 1 {
		t.Fatalf("la favorita debe seguir: %v", l)
	}
	if w, _ := watchRepo.ListByUser(t.Context(), user); len(w) != 1 {
		t.Fatalf("la vista debe seguir: %v", w)
	}
	// Y quitar el interés tampoco.
	if err := repo.Delete(t.Context(), user, 603); err != nil {
		t.Fatal(err)
	}
	if l, _ := likeRepo.ListByUser(t.Context(), user); len(l) != 1 {
		t.Fatalf("quitar el interés no debe quitar la favorita: %v", l)
	}
	if w, _ := watchRepo.ListByUser(t.Context(), user); len(w) != 1 {
		t.Fatalf("quitar el interés no debe quitar la vista: %v", w)
	}
}
