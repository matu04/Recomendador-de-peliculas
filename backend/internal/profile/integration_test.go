//go:build integration

package profile

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/auth"
	"backend/internal/likes"
	"backend/internal/users"
)

// Estos tests usan PostgreSQL REAL (TEST_DATABASE_URL) y las migraciones ya
// aplicadas. Los datos de prueba se borran por ID de usuario; ON DELETE CASCADE
// arrastra sus preferencias y favoritas.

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

func createUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	u, err := users.NewRepository(pool).Create(context.Background(), "profile_"+uuid.NewString(), "hash-de-prueba")
	if err != nil {
		t.Fatalf("no se pudo crear el usuario de prueba: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID); err != nil {
			t.Errorf("no se pudo borrar el usuario de prueba: %v", err)
		}
	})
	return u.ID
}

func TestRepository_GetPreferences_NotFoundBeforeSaving(t *testing.T) {
	pool := newTestPool(t)

	_, found, err := NewRepository(pool).GetPreferences(context.Background(), createUser(t, pool))

	if err != nil || found {
		t.Fatalf("se esperaba found=false sin error, fue %v, %v", found, err)
	}
}

func TestRepository_SaveAndGetPreferences_RoundTripAndReplace(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	userID := createUser(t, pool)

	first, err := repo.SavePreferences(ctx, userID, Preferences{
		FavoriteGenreIDs: []int{28, 878},
		AvoidedGenreIDs:  []int{27},
		TasteDescription: "Ciencia ficción con ñ y acentos áéí",
	})
	if err != nil {
		t.Fatalf("SavePreferences falló: %v", err)
	}
	got, found, err := repo.GetPreferences(ctx, userID)
	if err != nil || !found {
		t.Fatalf("GetPreferences: %v, found=%v", err, found)
	}
	if len(got.FavoriteGenreIDs) != 2 || got.FavoriteGenreIDs[1] != 878 || got.AvoidedGenreIDs[0] != 27 ||
		got.TasteDescription != "Ciencia ficción con ñ y acentos áéí" {
		t.Fatalf("no coincide con lo guardado: %+v", got)
	}

	time.Sleep(10 * time.Millisecond)
	second, err := repo.SavePreferences(ctx, userID, Preferences{FavoriteGenreIDs: []int{35}, AvoidedGenreIDs: []int{}})
	if err != nil {
		t.Fatalf("el segundo SavePreferences falló: %v", err)
	}
	if len(second.FavoriteGenreIDs) != 1 || second.FavoriteGenreIDs[0] != 35 || len(second.AvoidedGenreIDs) != 0 || second.TasteDescription != "" {
		t.Fatalf("debe reemplazar por completo lo anterior: %+v", second)
	}
	if !second.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("updated_at debe avanzar al reemplazar (%v -> %v)", first.UpdatedAt, second.UpdatedAt)
	}
	var rows int
	pool.QueryRow(ctx, `SELECT count(*) FROM user_preferences WHERE user_id = $1`, userID).Scan(&rows)
	if rows != 1 {
		t.Fatalf("debe haber una sola fila por usuario, hay %d", rows)
	}
}

func TestRepository_Preferences_AreIsolatedPerUser(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	a, b := createUser(t, pool), createUser(t, pool)

	repo.SavePreferences(ctx, a, Preferences{FavoriteGenreIDs: []int{28}})

	if _, found, _ := repo.GetPreferences(ctx, b); found {
		t.Fatal("el usuario B no debe ver las preferencias del usuario A")
	}
}

func TestDatabase_RejectsInvalidPreferencesEvenBypassingTheService(t *testing.T) {
	pool := newTestPool(t)
	ctx := context.Background()
	cases := map[string]struct {
		favorite, avoided string
		description       string
		constraint        string
	}{
		"géneros solapados": {"'{1,2}'", "'{2}'", "", "user_preferences_genres_disjoint"},
		"más de 20 géneros": {"ARRAY(SELECT generate_series(1,21))", "'{}'", "", "user_preferences_genres_limit"},
		"descripción larga": {"'{}'", "'{}'", strings.Repeat("a", 501), "user_preferences_description_length"},
	}
	for name, tc := range cases {
		userID := createUser(t, pool)
		_, err := pool.Exec(ctx,
			`INSERT INTO user_preferences (user_id, favorite_genre_ids, avoided_genre_ids, taste_description)
			 VALUES ($1, `+tc.favorite+`, `+tc.avoided+`, $2)`, userID, tc.description)
		pgErr, ok := err.(*pgconn.PgError)
		if !ok || pgErr.ConstraintName != tc.constraint {
			t.Errorf("%s: se esperaba violar %s, fue %v", name, tc.constraint, err)
		}
	}
}

func TestDatabase_DeletingTheUserDeletesItsPreferences(t *testing.T) {
	pool := newTestPool(t)
	ctx := context.Background()
	u, err := users.NewRepository(pool).Create(ctx, "profile_"+uuid.NewString(), "hash")
	if err != nil {
		t.Fatalf("no se pudo crear el usuario: %v", err)
	}
	NewRepository(pool).SavePreferences(ctx, u.ID, Preferences{FavoriteGenreIDs: []int{28}})

	pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, u.ID)

	var rows int
	pool.QueryRow(ctx, `SELECT count(*) FROM user_preferences WHERE user_id = $1`, u.ID).Scan(&rows)
	if rows != 0 {
		t.Fatalf("las preferencias deben borrarse en cascada, quedan %d", rows)
	}
}

// ---- HTTP → JWT → handlers → service → repositorios reales ----

var httpSecret = []byte("profile-http-integration-secret")

func newMux(pool *pgxpool.Pool) (*http.ServeMux, *likes.Service) {
	likeService := likes.NewService(likes.NewRepository(pool))
	svc := NewService(users.NewRepository(pool), NewRepository(pool), likeService, likes.MinFavoritesForRecommendation)
	requireAuth := auth.RequireAuth(httpSecret)

	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/me", requireAuth(MeHandler(svc)))
	mux.Handle("GET /api/v1/me/preferences", requireAuth(GetPreferencesHandler(svc)))
	mux.Handle("PUT /api/v1/me/preferences", requireAuth(PutPreferencesHandler(svc)))
	return mux, likeService
}

func call(mux *http.ServeMux, method, path, body string, userID uuid.UUID) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if userID != uuid.Nil {
		token, _, _ := auth.GenerateToken(userID, httpSecret, time.Hour)
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestHTTP_OnboardingJourney_MeReflectsPreferencesAndFavorites(t *testing.T) {
	pool := newTestPool(t)
	mux, likeService := newMux(pool)
	userID := createUser(t, pool)

	var me meResponse
	json.Unmarshal(call(mux, "GET", "/api/v1/me", "", userID).Body.Bytes(), &me)
	if me.HasPreferences || me.FavoritesCount != 0 || me.CanRequestRecommendation || me.OnboardingCompleted || me.MinFavorites != 5 {
		t.Fatalf("un usuario nuevo debe tener todo pendiente: %+v", me)
	}

	put := call(mux, "PUT", "/api/v1/me/preferences",
		`{"favorite_genre_ids":[28,878],"avoided_genre_ids":[27],"taste_description":"me gusta pensar"}`, userID)
	if put.Code != http.StatusOK {
		t.Fatalf("PUT esperado 200, fue %d: %s", put.Code, put.Body.String())
	}
	var prefs preferencesResponse
	json.Unmarshal(call(mux, "GET", "/api/v1/me/preferences", "", userID).Body.Bytes(), &prefs)
	if !prefs.Configured || len(prefs.FavoriteGenreIDs) != 2 || prefs.AvoidedGenreIDs[0] != 27 || prefs.TasteDescription != "me gusta pensar" {
		t.Fatalf("GET no refleja lo guardado: %+v", prefs)
	}

	for id := 1; id <= 4; id++ {
		likeService.Like(context.Background(), userID, id, "Película", nil)
	}
	json.Unmarshal(call(mux, "GET", "/api/v1/me", "", userID).Body.Bytes(), &me)
	if !me.HasPreferences || me.FavoritesCount != 4 || me.CanRequestRecommendation || me.OnboardingCompleted {
		t.Fatalf("con 4 favoritas el onboarding sigue incompleto: %+v", me)
	}

	likeService.Like(context.Background(), userID, 5, "Película", nil)
	json.Unmarshal(call(mux, "GET", "/api/v1/me", "", userID).Body.Bytes(), &me)
	if me.FavoritesCount != 5 || !me.CanRequestRecommendation || !me.OnboardingCompleted {
		t.Fatalf("con 5 favoritas y preferencias el onboarding se completa: %+v", me)
	}

	likeService.Unlike(context.Background(), userID, 5)
	json.Unmarshal(call(mux, "GET", "/api/v1/me", "", userID).Body.Bytes(), &me)
	if me.CanRequestRecommendation || me.OnboardingCompleted {
		t.Fatalf("al quitar una favorita vuelve a quedar bloqueado: %+v", me)
	}
}

func TestHTTP_Preferences_AreScopedToTheTokenUser(t *testing.T) {
	pool := newTestPool(t)
	mux, _ := newMux(pool)
	a, b := createUser(t, pool), createUser(t, pool)

	call(mux, "PUT", "/api/v1/me/preferences", `{"favorite_genre_ids":[28],"taste_description":"solo de A"}`, a)

	var prefsB preferencesResponse
	json.Unmarshal(call(mux, "GET", "/api/v1/me/preferences", "", b).Body.Bytes(), &prefsB)
	if prefsB.Configured || prefsB.TasteDescription != "" || len(prefsB.FavoriteGenreIDs) != 0 {
		t.Fatalf("B no debe ver las preferencias de A: %+v", prefsB)
	}

	call(mux, "PUT", "/api/v1/me/preferences", `{"favorite_genre_ids":[35],"taste_description":"de B"}`, b)
	var prefsA preferencesResponse
	json.Unmarshal(call(mux, "GET", "/api/v1/me/preferences", "", a).Body.Bytes(), &prefsA)
	if prefsA.TasteDescription != "solo de A" || prefsA.FavoriteGenreIDs[0] != 28 {
		t.Fatalf("editar como B no debe alterar las de A: %+v", prefsA)
	}
}

func TestHTTP_InvalidPreferences_AreRejectedAndNotStored(t *testing.T) {
	pool := newTestPool(t)
	mux, _ := newMux(pool)
	userID := createUser(t, pool)

	rec := call(mux, "PUT", "/api/v1/me/preferences", `{"favorite_genre_ids":[28],"avoided_genre_ids":[28]}`, userID)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("esperado 400, fue %d: %s", rec.Code, rec.Body.String())
	}
	var prefs preferencesResponse
	json.Unmarshal(call(mux, "GET", "/api/v1/me/preferences", "", userID).Body.Bytes(), &prefs)
	if prefs.Configured {
		t.Fatal("un PUT rechazado no debe dejar preferencias guardadas")
	}
}

func TestHTTP_ProfileEndpoints_RequireAuthentication(t *testing.T) {
	pool := newTestPool(t)
	mux, _ := newMux(pool)

	for _, route := range [][2]string{{"GET", "/api/v1/me"}, {"GET", "/api/v1/me/preferences"}, {"PUT", "/api/v1/me/preferences"}} {
		if rec := call(mux, route[0], route[1], `{}`, uuid.Nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sin token: esperado 401, fue %d", route[0], route[1], rec.Code)
		}
	}
}

func TestHTTP_TokenOfADeletedUser_IsUnauthorized(t *testing.T) {
	pool := newTestPool(t)
	mux, _ := newMux(pool)
	u, _ := users.NewRepository(pool).Create(context.Background(), "profile_"+uuid.NewString(), "hash")
	pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID)

	if rec := call(mux, "GET", "/api/v1/me", "", u.ID); rec.Code != http.StatusUnauthorized {
		t.Fatalf("esperado 401 para un usuario inexistente, fue %d", rec.Code)
	}
}
