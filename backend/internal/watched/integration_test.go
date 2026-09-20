//go:build integration

package watched

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/likes"
	"backend/internal/users"
)

// Estos tests usan PostgreSQL REAL (TEST_DATABASE_URL); se saltan sin ella.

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

func createTestUser(t *testing.T, pool *pgxpool.Pool, username string) uuid.UUID {
	t.Helper()
	// El sufijo aleatorio hace el test repetible sobre la misma base.
	u, err := users.NewRepository(pool).Create(context.Background(), username+"_"+uuid.NewString()[:8], "hash-de-prueba")
	if err != nil {
		t.Fatalf("no se pudo crear usuario de prueba: %v", err)
	}
	return u.ID
}

func findWatch(t *testing.T, repo *Repository, userID uuid.UUID, movieID int) (Watch, bool) {
	t.Helper()
	list, err := repo.ListByUser(t.Context(), userID)
	if err != nil {
		t.Fatalf("ListByUser falló: %v", err)
	}
	for _, w := range list {
		if w.TMDBMovieID == movieID {
			return w, true
		}
	}
	return Watch{}, false
}

func TestRepository_RatingImpliesWatched(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	user := createTestUser(t, pool, "watch_rate_"+t.Name())

	w, err := repo.Upsert(t.Context(), user, 603, "The Matrix", nil, intPtr(5))
	if err != nil || w.Rating == nil || *w.Rating != 5 {
		t.Fatalf("puntuar debe crear la vista con su nota: %+v, %v", w, err)
	}
	if got, ok := findWatch(t, repo, user, 603); !ok || got.Rating == nil || *got.Rating != 5 {
		t.Fatalf("la película puntuada debe figurar como vista: %+v %v", got, ok)
	}
}

func TestRepository_ChangeRating_UpdatesSameRow(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	user := createTestUser(t, pool, "watch_change_"+t.Name())

	first, _ := repo.Upsert(t.Context(), user, 603, "The Matrix", nil, intPtr(2))
	second, err := repo.Upsert(t.Context(), user, 603, "The Matrix", nil, intPtr(4))
	if err != nil || second.Rating == nil || *second.Rating != 4 {
		t.Fatalf("cambiar la nota: %+v, %v", second, err)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("debe actualizarse la misma fila (created_at igual)")
	}
	list, _ := repo.ListByUser(t.Context(), user)
	if len(list) != 1 {
		t.Fatalf("no debe duplicar filas, hay %d", len(list))
	}
}

func TestRepository_MarkWatchedAgainWithoutRating_KeepsRating(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	user := createTestUser(t, pool, "watch_keep_"+t.Name())

	repo.Upsert(t.Context(), user, 603, "The Matrix", nil, intPtr(3))
	w, err := repo.Upsert(t.Context(), user, 603, "The Matrix", nil, nil)
	if err != nil || w.Rating == nil || *w.Rating != 3 {
		t.Fatalf("volver a marcar como vista no debe borrar la nota: %+v, %v", w, err)
	}
}

func TestRepository_WatchedWithoutRating(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	user := createTestUser(t, pool, "watch_norate_"+t.Name())

	w, err := repo.Upsert(t.Context(), user, 11, "Star Wars", nil, nil)
	if err != nil || w.Rating != nil {
		t.Fatalf("una película puede estar vista sin nota: %+v, %v", w, err)
	}
}

func TestRepository_ClearRating_KeepsMovieWatched(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	user := createTestUser(t, pool, "watch_clear_"+t.Name())
	repo.Upsert(t.Context(), user, 603, "The Matrix", nil, intPtr(5))

	if err := repo.ClearRating(t.Context(), user, 603); err != nil {
		t.Fatalf("ClearRating falló: %v", err)
	}
	got, ok := findWatch(t, repo, user, 603)
	if !ok || got.Rating != nil {
		t.Fatalf("debe seguir vista y sin nota: %+v %v", got, ok)
	}
	// Idempotente, también sobre una película que no está en vistas.
	if err := repo.ClearRating(t.Context(), user, 603); err != nil {
		t.Fatalf("segundo ClearRating: %v", err)
	}
	if err := repo.ClearRating(t.Context(), user, 999); err != nil {
		t.Fatalf("ClearRating sobre inexistente: %v", err)
	}
	if _, ok := findWatch(t, repo, user, 999); ok {
		t.Fatalf("ClearRating no debe crear vistas")
	}
}

func TestRepository_Unwatch_RemovesRatingToo(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	user := createTestUser(t, pool, "watch_unwatch_"+t.Name())
	repo.Upsert(t.Context(), user, 603, "The Matrix", nil, intPtr(5))

	if err := repo.Delete(t.Context(), user, 603); err != nil {
		t.Fatalf("Delete falló: %v", err)
	}
	if _, ok := findWatch(t, repo, user, 603); ok {
		t.Fatalf("quitar de vistas debe eliminar la fila")
	}
	// Al volver a marcarla no reaparece la nota anterior.
	w, err := repo.Upsert(t.Context(), user, 603, "The Matrix", nil, nil)
	if err != nil || w.Rating != nil {
		t.Fatalf("la nota no debe sobrevivir a quitar de vistas: %+v, %v", w, err)
	}
	if err := repo.Delete(t.Context(), user, 12345); err != nil {
		t.Fatalf("Delete es idempotente: %v", err)
	}
}

func TestRepository_DatabaseRejectsInvalidRating(t *testing.T) {
	pool := newTestPool(t)
	user := createTestUser(t, pool, "watch_check_"+t.Name())
	for _, bad := range []int{0, 6, -1} {
		_, err := pool.Exec(t.Context(),
			`INSERT INTO movie_watches (user_id, tmdb_movie_id, title, rating) VALUES ($1, $2, 'x', $3)`,
			user, 100+bad, bad)
		if err == nil {
			t.Fatalf("PostgreSQL debe rechazar rating=%d", bad)
		}
	}
}

func TestFavoritesAndWatched_AreIndependent(t *testing.T) {
	pool := newTestPool(t)
	watches := NewRepository(pool)
	favorites := likes.NewRepository(pool)
	user := createTestUser(t, pool, "watch_fav_"+t.Name())

	// Una película puede estar a la vez en favoritas y en vistas (con nota).
	if _, err := favorites.Upsert(t.Context(), user, 603, "The Matrix", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := watches.Upsert(t.Context(), user, 603, "The Matrix", nil, intPtr(4)); err != nil {
		t.Fatal(err)
	}

	// Quitar la favorita no modifica la vista ni su puntuación.
	if err := favorites.Delete(t.Context(), user, 603); err != nil {
		t.Fatal(err)
	}
	got, ok := findWatch(t, watches, user, 603)
	if !ok || got.Rating == nil || *got.Rating != 4 {
		t.Fatalf("quitar la favorita alteró la vista: %+v %v", got, ok)
	}

	// Y a la inversa: quitar de vistas no toca las favoritas.
	favorites.Upsert(t.Context(), user, 603, "The Matrix", nil)
	watches.Delete(t.Context(), user, 603)
	list, _ := favorites.ListByUser(t.Context(), user)
	if len(list) != 1 {
		t.Fatalf("quitar de vistas alteró las favoritas: %+v", list)
	}
}

func TestRepository_UserIsolation(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	owner := createTestUser(t, pool, "watch_owner_"+t.Name())
	other := createTestUser(t, pool, "watch_other_"+t.Name())
	repo.Upsert(t.Context(), owner, 603, "The Matrix", nil, intPtr(5))

	// Las operaciones del otro usuario sobre el mismo ID no tocan la fila del dueño.
	repo.ClearRating(t.Context(), other, 603)
	repo.Delete(t.Context(), other, 603)
	otherWatch, _ := repo.Upsert(t.Context(), other, 603, "The Matrix", nil, intPtr(1))

	got, ok := findWatch(t, repo, owner, 603)
	if !ok || got.Rating == nil || *got.Rating != 5 {
		t.Fatalf("la vista del dueño fue alterada: %+v %v", got, ok)
	}
	if otherWatch.Rating == nil || *otherWatch.Rating != 1 {
		t.Fatalf("cada usuario tiene su propia nota: %+v", otherWatch)
	}
	if list, _ := repo.ListByUser(t.Context(), other); len(list) != 1 {
		t.Fatalf("el listado solo incluye lo propio: %+v", list)
	}
}

func TestHTTP_UserCannotModifyAnotherUsersWatches(t *testing.T) {
	pool := newTestPool(t)
	svc := NewService(NewRepository(pool))
	mux := newMux(svc)
	owner := createTestUser(t, pool, "watch_http_owner_"+t.Name())
	intruder := createTestUser(t, pool, "watch_http_intruder_"+t.Name())

	if rec := do(mux, "PUT", "/api/v1/watched/603", `{"title":"The Matrix","rating":5}`, owner); rec.Code != http.StatusOK {
		t.Fatalf("PUT del dueño: %d %s", rec.Code, rec.Body.String())
	}

	// El intruso no puede pasar el user_id del dueño ni por body ni por path: la
	// identidad sale solo del token. Sus operaciones solo afectan su propia lista.
	do(mux, "PUT", "/api/v1/watched/603", `{"title":"The Matrix","rating":1,"user_id":"`+owner.String()+`"}`, intruder)
	do(mux, "DELETE", "/api/v1/watched/603/rating", "", intruder)
	do(mux, "DELETE", "/api/v1/watched/603", "", intruder)

	rec := do(mux, "GET", "/api/v1/watched", "", owner)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"rating":5`) {
		t.Fatalf("la vista del dueño debe seguir intacta: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(mux, "GET", "/api/v1/watched", "", intruder); strings.Contains(rec.Body.String(), `"rating":5`) {
		t.Fatalf("el intruso no debe ver datos del dueño: %s", rec.Body.String())
	}

	// Flujo completo por HTTP: quitar solo la nota y luego quitar de vistas.
	if rec := do(mux, "DELETE", "/api/v1/watched/603/rating", "", owner); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE rating: %d", rec.Code)
	}
	if rec := do(mux, "GET", "/api/v1/watched", "", owner); !strings.Contains(rec.Body.String(), `"rating":null`) || !strings.Contains(rec.Body.String(), `"tmdb_movie_id":603`) {
		t.Fatalf("sin nota pero vista: %s", rec.Body.String())
	}
	if rec := do(mux, "DELETE", "/api/v1/watched/603", "", owner); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE watched: %d", rec.Code)
	}
	if rec := do(mux, "GET", "/api/v1/watched", "", owner); !strings.Contains(rec.Body.String(), `"watched":[]`) {
		t.Fatalf("debe quedar vacío: %s", rec.Body.String())
	}
}
