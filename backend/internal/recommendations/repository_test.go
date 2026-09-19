//go:build integration

package recommendations

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/users"
)

const (
	testMaxAttempts      = 4
	testExhaustedMessage = "intentos agotados (mensaje de prueba)"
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

func createTestUser(t *testing.T, pool *pgxpool.Pool, username string) uuid.UUID {
	t.Helper()
	repo := users.NewRepository(pool)
	u, err := repo.Create(context.Background(), username, "hash-de-prueba")
	if err != nil {
		t.Fatalf("no se pudo crear usuario de prueba: %v", err)
	}
	// Borrar el usuario (ON DELETE CASCADE limpia sus requests y
	// recomendaciones) permite reejecutar los tests sobre la misma base.
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID)
	})
	return u.ID
}

// newPendingRequest crea un usuario nuevo y una request PENDING. El
// username usa un UUID para que los tests puedan reejecutarse sobre la
// misma base sin chocar con el UNIQUE de users.username.
func newPendingRequest(t *testing.T, pool *pgxpool.Pool, repo *Repository) (requestID, userID uuid.UUID) {
	t.Helper()
	userID = createTestUser(t, pool, "rec_"+uuid.NewString())
	req, err := repo.Create(context.Background(), userID, RequestParams{Locale: "es"})
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	return req.ID, userID
}

// newProcessingRequest devuelve una request en PROCESSING con attempts=1.
func newProcessingRequest(t *testing.T, pool *pgxpool.Pool, repo *Repository) (requestID, userID uuid.UUID) {
	t.Helper()
	requestID, userID = newPendingRequest(t, pool, repo)
	if _, ok, err := repo.ClaimForProcessing(context.Background(), requestID, testMaxAttempts, testExhaustedMessage); err != nil || !ok {
		t.Fatalf("no se pudo dejar la request en PROCESSING: ok=%v err=%v", ok, err)
	}
	return requestID, userID
}

func getRequest(t *testing.T, repo *Repository, id uuid.UUID) Request {
	t.Helper()
	var req Request
	err := repo.pool.QueryRow(context.Background(),
		`SELECT id, user_id, status, attempts, last_error, created_at, updated_at
		 FROM recommendation_requests WHERE id = $1`, id,
	).Scan(&req.ID, &req.UserID, &req.Status, &req.Attempts, &req.LastError, &req.CreatedAt, &req.UpdatedAt)
	if err != nil {
		t.Fatalf("no se pudo leer la request %v: %v", id, err)
	}
	return req
}

func sampleRecommendation() Recommendation {
	return Recommendation{TMDBMovieID: 603, Title: "The Matrix", Reasoning: "Porque te gustó la ciencia ficción."}
}

func countRecommendations(t *testing.T, pool *pgxpool.Pool, requestID uuid.UUID) int {
	t.Helper()
	var n int
	err := pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM recommendations WHERE request_id = $1`, requestID).Scan(&n)
	if err != nil {
		t.Fatalf("no se pudo contar recomendaciones: %v", err)
	}
	return n
}

func readRecommendation(t *testing.T, pool *pgxpool.Pool, requestID uuid.UUID) Recommendation {
	t.Helper()
	var rec Recommendation
	err := pool.QueryRow(context.Background(),
		`SELECT tmdb_movie_id, title, poster_path, reasoning FROM recommendations WHERE request_id = $1`, requestID,
	).Scan(&rec.TMDBMovieID, &rec.Title, &rec.PosterPath, &rec.Reasoning)
	if err != nil {
		t.Fatalf("no se pudo leer la recomendación: %v", err)
	}
	return rec
}

func TestRepository_Create_DefaultsToPending(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "rec_create_"+t.Name())

	req, err := repo.Create(context.Background(), userID, RequestParams{Locale: "es"})
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	if req.Status != StatusPending {
		t.Fatalf("status esperado PENDING, fue %v", req.Status)
	}
	if req.Attempts != 0 {
		t.Fatalf("attempts esperado 0, fue %d", req.Attempts)
	}
	if req.UserID != userID {
		t.Fatalf("user_id esperado %v, fue %v", userID, req.UserID)
	}
}

func TestRepository_ClaimForProcessing_Success(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "rec_claim_"+t.Name())
	ctx := context.Background()

	created, err := repo.Create(ctx, userID, RequestParams{Locale: "es"})
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	claimed, ok, err := repo.ClaimForProcessing(ctx, created.ID, testMaxAttempts, testExhaustedMessage)
	if err != nil {
		t.Fatalf("ClaimForProcessing falló: %v", err)
	}
	if !ok {
		t.Fatal("se esperaba ok=true")
	}
	if claimed.Status != StatusProcessing {
		t.Fatalf("status esperado PROCESSING, fue %v", claimed.Status)
	}
	if claimed.Attempts != 1 {
		t.Fatalf("attempts esperado 1, fue %d", claimed.Attempts)
	}
}

// Recuperación tras un crash: el worker murió con la request en
// PROCESSING y el mensaje volvió a la cola; el nuevo claim debe retomarla.
func TestRepository_ClaimForProcessing_FromProcessing_RecoversAndCountsAttempt(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newProcessingRequest(t, pool, repo)

	claimed, ok, err := repo.ClaimForProcessing(ctx, id, testMaxAttempts, testExhaustedMessage)
	if err != nil || !ok {
		t.Fatalf("el claim desde PROCESSING debería tener éxito: ok=%v err=%v", ok, err)
	}
	if claimed.Status != StatusProcessing {
		t.Fatalf("status esperado PROCESSING, fue %v", claimed.Status)
	}
	if claimed.Attempts != 2 {
		t.Fatalf("la recuperación cuenta como un intento más: attempts esperado 2, fue %d", claimed.Attempts)
	}
}

func TestRepository_ClaimForProcessing_FromRetrying(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newProcessingRequest(t, pool, repo)

	if ok, err := repo.MarkRetrying(ctx, id, "proveedor no disponible"); err != nil || !ok {
		t.Fatalf("MarkRetrying falló: ok=%v err=%v", ok, err)
	}

	claimed, ok, err := repo.ClaimForProcessing(ctx, id, testMaxAttempts, testExhaustedMessage)
	if err != nil || !ok {
		t.Fatalf("el claim desde RETRYING debería tener éxito: ok=%v err=%v", ok, err)
	}
	if claimed.Status != StatusProcessing || claimed.Attempts != 2 {
		t.Fatalf("esperado PROCESSING con attempts=2, fue %v con %d", claimed.Status, claimed.Attempts)
	}
}

func TestRepository_ClaimForProcessing_TerminalStates_NotClaimable(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	completedID, _ := newProcessingRequest(t, pool, repo)
	if ok, err := repo.Complete(ctx, completedID, sampleRecommendation()); err != nil || !ok {
		t.Fatalf("Complete falló: ok=%v err=%v", ok, err)
	}
	failedID, _ := newProcessingRequest(t, pool, repo)
	if ok, err := repo.MarkProcessingFailed(ctx, failedID, "error definitivo"); err != nil || !ok {
		t.Fatalf("MarkProcessingFailed falló: ok=%v err=%v", ok, err)
	}

	for name, id := range map[string]uuid.UUID{"COMPLETED": completedID, "FAILED": failedID} {
		_, ok, err := repo.ClaimForProcessing(ctx, id, testMaxAttempts, testExhaustedMessage)
		if err != nil {
			t.Fatalf("%s: no debería haber error: %v", name, err)
		}
		if ok {
			t.Fatalf("%s: una request terminal no debe poder reclamarse", name)
		}
		if got := getRequest(t, repo, id); got.Attempts != 1 {
			t.Fatalf("%s: attempts no debe cambiar en un claim fallido, fue %d", name, got.Attempts)
		}
	}
}

func TestRepository_ClaimForProcessing_NonExistentID(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)

	_, ok, err := repo.ClaimForProcessing(context.Background(), uuid.New(), testMaxAttempts, testExhaustedMessage)
	if err != nil {
		t.Fatalf("un id inexistente no debería producir error: %v", err)
	}
	if ok {
		t.Fatal("se esperaba ok=false para un id inexistente")
	}
}

// Sobre una request terminal, la protección sí es a nivel SQL: ningún claim
// concurrente puede ganar. (Sobre PROCESSING ya no: ver la nota en
// ClaimForProcessing sobre el invariante de un solo worker.)
func TestRepository_ClaimForProcessing_ConcurrentClaims_OnTerminal_NoneWins(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newProcessingRequest(t, pool, repo)
	if ok, err := repo.Complete(ctx, id, sampleRecommendation()); err != nil || !ok {
		t.Fatalf("Complete falló: ok=%v err=%v", ok, err)
	}

	const claims = 10
	var wg sync.WaitGroup
	var wins atomic.Int32
	for i := 0; i < claims; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, ok, err := repo.ClaimForProcessing(ctx, id, testMaxAttempts, testExhaustedMessage)
			if err != nil {
				t.Errorf("claim concurrente falló: %v", err)
				return
			}
			if ok {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()

	if wins.Load() != 0 {
		t.Fatalf("ningún claim sobre una request COMPLETED debería ganar, ganaron %d", wins.Load())
	}
}

func TestRepository_MarkRetrying_OnlyFromProcessing(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	id, _ := newProcessingRequest(t, pool, repo)
	ok, err := repo.MarkRetrying(ctx, id, "timeout del proveedor")
	if err != nil || !ok {
		t.Fatalf("MarkRetrying desde PROCESSING debería tener éxito: ok=%v err=%v", ok, err)
	}
	got := getRequest(t, repo, id)
	if got.Status != StatusRetrying {
		t.Fatalf("status esperado RETRYING, fue %v", got.Status)
	}
	if got.LastError == nil || *got.LastError != "timeout del proveedor" {
		t.Fatalf("last_error inesperado: %v", got.LastError)
	}
	if got.Attempts != 1 {
		t.Fatalf("MarkRetrying no debe tocar attempts, fue %d", got.Attempts)
	}

	// Ya está RETRYING: repetir la transición no debe hacer nada.
	if ok, err := repo.MarkRetrying(ctx, id, "otro"); err != nil || ok {
		t.Fatalf("MarkRetrying desde RETRYING debería devolver ok=false: ok=%v err=%v", ok, err)
	}

	// Desde PENDING tampoco.
	pendingID, _ := newPendingRequest(t, pool, repo)
	if ok, err := repo.MarkRetrying(ctx, pendingID, "x"); err != nil || ok {
		t.Fatalf("MarkRetrying desde PENDING debería devolver ok=false: ok=%v err=%v", ok, err)
	}
	if got := getRequest(t, repo, pendingID); got.Status != StatusPending {
		t.Fatalf("la request PENDING no debe cambiar, quedó %v", got.Status)
	}
}

func TestRepository_MarkProcessingFailed_OnlyFromProcessing(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	id, _ := newProcessingRequest(t, pool, repo)
	ok, err := repo.MarkProcessingFailed(ctx, id, "intentos agotados")
	if err != nil || !ok {
		t.Fatalf("MarkProcessingFailed desde PROCESSING debería tener éxito: ok=%v err=%v", ok, err)
	}
	got := getRequest(t, repo, id)
	if got.Status != StatusFailed {
		t.Fatalf("status esperado FAILED, fue %v", got.Status)
	}
	if got.LastError == nil || *got.LastError != "intentos agotados" {
		t.Fatalf("last_error inesperado: %v", got.LastError)
	}

	// Una request FAILED no vuelve a transicionar.
	if ok, err := repo.MarkProcessingFailed(ctx, id, "otro"); err != nil || ok {
		t.Fatalf("segundo MarkProcessingFailed debería devolver ok=false: ok=%v err=%v", ok, err)
	}
	if got := getRequest(t, repo, id); *got.LastError != "intentos agotados" {
		t.Fatalf("el last_error original no debe pisarse, fue %q", *got.LastError)
	}

	// Una request COMPLETED no puede pasar a FAILED (un intento tardío no
	// debe deshacer un resultado ya persistido).
	completedID, _ := newProcessingRequest(t, pool, repo)
	if ok, err := repo.Complete(ctx, completedID, sampleRecommendation()); err != nil || !ok {
		t.Fatalf("Complete falló: ok=%v err=%v", ok, err)
	}
	if ok, err := repo.MarkProcessingFailed(ctx, completedID, "tardío"); err != nil || ok {
		t.Fatalf("MarkProcessingFailed sobre COMPLETED debería devolver ok=false: ok=%v err=%v", ok, err)
	}
	if got := getRequest(t, repo, completedID); got.Status != StatusCompleted {
		t.Fatalf("la request COMPLETED debe seguir COMPLETED, fue %v", got.Status)
	}

	// Desde PENDING tampoco (para eso existe MarkFailed).
	pendingID, _ := newPendingRequest(t, pool, repo)
	if ok, err := repo.MarkProcessingFailed(ctx, pendingID, "x"); err != nil || ok {
		t.Fatalf("MarkProcessingFailed desde PENDING debería devolver ok=false: ok=%v err=%v", ok, err)
	}
}

func TestRepository_Complete_PersistsRecommendationAndCompletesRequest(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, userID := newProcessingRequest(t, pool, repo)

	// Un fallo previo deja last_error; Complete debe limpiarlo.
	if ok, err := repo.MarkRetrying(ctx, id, "fallo temporal"); err != nil || !ok {
		t.Fatalf("MarkRetrying falló: ok=%v err=%v", ok, err)
	}
	if _, ok, err := repo.ClaimForProcessing(ctx, id, testMaxAttempts, testExhaustedMessage); err != nil || !ok {
		t.Fatalf("ClaimForProcessing falló: ok=%v err=%v", ok, err)
	}

	poster := "/poster.jpg"
	rec := Recommendation{TMDBMovieID: 603, Title: "The Matrix", PosterPath: &poster, Reasoning: "Porque te gustó ciencia ficción."}
	ok, err := repo.Complete(ctx, id, rec)
	if err != nil || !ok {
		t.Fatalf("Complete debería tener éxito: ok=%v err=%v", ok, err)
	}

	got, err := repo.GetByIDForUser(ctx, id, userID)
	if err != nil {
		t.Fatalf("GetByIDForUser falló: %v", err)
	}
	if got.Status != StatusCompleted {
		t.Fatalf("status esperado COMPLETED, fue %v", got.Status)
	}
	if got.LastError != nil {
		t.Fatalf("Complete debe limpiar last_error, fue %q", *got.LastError)
	}
	if got.Attempts != 2 {
		t.Fatalf("attempts esperado 2, fue %d", got.Attempts)
	}

	stored := readRecommendation(t, pool, id)
	if stored.TMDBMovieID != 603 || stored.Title != "The Matrix" || stored.Reasoning != rec.Reasoning {
		t.Fatalf("recomendación persistida inesperada: %+v", stored)
	}
	if stored.PosterPath == nil || *stored.PosterPath != poster {
		t.Fatalf("poster_path inesperado: %v", stored.PosterPath)
	}
}

func TestRepository_Complete_NullPosterPath(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newProcessingRequest(t, pool, repo)

	rec := Recommendation{TMDBMovieID: 1, Title: "Sin poster", PosterPath: nil, Reasoning: "x"}
	if ok, err := repo.Complete(context.Background(), id, rec); err != nil || !ok {
		t.Fatalf("Complete falló: ok=%v err=%v", ok, err)
	}
	if stored := readRecommendation(t, pool, id); stored.PosterPath != nil {
		t.Fatalf("poster_path debería preservarse como NULL, fue %q", *stored.PosterPath)
	}
}

func TestRepository_Complete_NotFromProcessing_DoesNothing(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	pendingID, _ := newPendingRequest(t, pool, repo)

	retryingID, _ := newProcessingRequest(t, pool, repo)
	if ok, err := repo.MarkRetrying(ctx, retryingID, "x"); err != nil || !ok {
		t.Fatalf("MarkRetrying falló: ok=%v err=%v", ok, err)
	}

	failedID, _ := newProcessingRequest(t, pool, repo)
	if ok, err := repo.MarkProcessingFailed(ctx, failedID, "x"); err != nil || !ok {
		t.Fatalf("MarkProcessingFailed falló: ok=%v err=%v", ok, err)
	}

	cases := map[string]struct {
		id   uuid.UUID
		want Status
	}{
		"PENDING":     {pendingID, StatusPending},
		"RETRYING":    {retryingID, StatusRetrying},
		"FAILED":      {failedID, StatusFailed},
		"inexistente": {uuid.New(), ""},
	}
	for name, c := range cases {
		ok, err := repo.Complete(ctx, c.id, sampleRecommendation())
		if err != nil {
			t.Fatalf("%s: no debería haber error: %v", name, err)
		}
		if ok {
			t.Fatalf("%s: Complete solo debe aplicar desde PROCESSING", name)
		}
		if count := countRecommendations(t, pool, c.id); count != 0 {
			t.Fatalf("%s: no debe insertarse ninguna recomendación, hay %d", name, count)
		}
		if c.want != "" {
			if got := getRequest(t, repo, c.id); got.Status != c.want {
				t.Fatalf("%s: el estado no debe cambiar, quedó %v", name, got.Status)
			}
		}
	}
}

func TestRepository_Complete_Twice_KeepsFirstResult(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newProcessingRequest(t, pool, repo)

	first := Recommendation{TMDBMovieID: 10, Title: "Primera", Reasoning: "a"}
	if ok, err := repo.Complete(ctx, id, first); err != nil || !ok {
		t.Fatalf("primer Complete falló: ok=%v err=%v", ok, err)
	}

	second := Recommendation{TMDBMovieID: 20, Title: "Segunda", Reasoning: "b"}
	ok, err := repo.Complete(ctx, id, second)
	if err != nil {
		t.Fatalf("el segundo Complete no debería fallar: %v", err)
	}
	if ok {
		t.Fatal("el segundo Complete debería devolver ok=false")
	}
	if count := countRecommendations(t, pool, id); count != 1 {
		t.Fatalf("debe haber exactamente 1 recomendación, hay %d", count)
	}
	if stored := readRecommendation(t, pool, id); stored.Title != "Primera" {
		t.Fatalf("el primer resultado no debe pisarse, quedó %q", stored.Title)
	}
}

// Dos intentos que terminan a la vez (por ejemplo uno "tardío"): solo uno
// puede persistir su resultado, y queda exactamente una recomendación.
func TestRepository_Complete_Concurrent_OnlyOneWins(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newProcessingRequest(t, pool, repo)

	const callers = 10
	var wg sync.WaitGroup
	var wins atomic.Int32
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := Recommendation{TMDBMovieID: i + 1, Title: "Concurrente", Reasoning: "x"}
			ok, err := repo.Complete(ctx, id, rec)
			if err != nil {
				t.Errorf("Complete concurrente falló: %v", err)
				return
			}
			if ok {
				wins.Add(1)
			}
		}(i)
	}
	wg.Wait()

	if wins.Load() != 1 {
		t.Fatalf("se esperaba exactamente 1 Complete ganador, hubo %d", wins.Load())
	}
	if count := countRecommendations(t, pool, id); count != 1 {
		t.Fatalf("debe haber exactamente 1 recomendación, hay %d", count)
	}
}

// Atomicidad: si el INSERT falla, el UPDATE a COMPLETED se revierte. Se
// fuerza el fallo insertando a mano una recomendación para la request
// (estado inconsistente que viola UNIQUE(request_id) en el INSERT).
func TestRepository_Complete_InsertFailure_RollsBackStatus(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newProcessingRequest(t, pool, repo)

	_, err := pool.Exec(ctx,
		`INSERT INTO recommendations (request_id, tmdb_movie_id, title, reasoning) VALUES ($1, 1, 'Previa', 'x')`, id)
	if err != nil {
		t.Fatalf("no se pudo preparar el estado inconsistente: %v", err)
	}

	ok, err := repo.Complete(ctx, id, sampleRecommendation())
	if err == nil {
		t.Fatal("se esperaba error por violación de UNIQUE(request_id)")
	}
	if ok {
		t.Fatal("ok debe ser false cuando la transacción falla")
	}
	if got := getRequest(t, repo, id); got.Status != StatusProcessing {
		t.Fatalf("el rollback debe dejar la request en PROCESSING, quedó %v", got.Status)
	}
}

// Ciclo completo con reintento y crash: PENDING -> PROCESSING -> RETRYING
// -> PROCESSING -> (crash: sigue PROCESSING) -> PROCESSING -> COMPLETED.
func TestRepository_FullLifecycle_WithRetryAndCrashRecovery(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()
	id, _ := newPendingRequest(t, pool, repo)

	steps := []struct {
		name         string
		do           func() (bool, error)
		wantStatus   Status
		wantAttempts int
	}{
		{"claim inicial", func() (bool, error) {
			_, ok, err := repo.ClaimForProcessing(ctx, id, testMaxAttempts, testExhaustedMessage)
			return ok, err
		}, StatusProcessing, 1},
		{"fallo temporal", func() (bool, error) { return repo.MarkRetrying(ctx, id, "429") }, StatusRetrying, 1},
		{"segundo intento", func() (bool, error) {
			_, ok, err := repo.ClaimForProcessing(ctx, id, testMaxAttempts, testExhaustedMessage)
			return ok, err
		}, StatusProcessing, 2},
		{"recuperación tras crash", func() (bool, error) {
			_, ok, err := repo.ClaimForProcessing(ctx, id, testMaxAttempts, testExhaustedMessage)
			return ok, err
		}, StatusProcessing, 3},
		{"complete", func() (bool, error) { return repo.Complete(ctx, id, sampleRecommendation()) }, StatusCompleted, 3},
	}
	for _, step := range steps {
		ok, err := step.do()
		if err != nil || !ok {
			t.Fatalf("%s: ok=%v err=%v", step.name, ok, err)
		}
		got := getRequest(t, repo, id)
		if got.Status != step.wantStatus || got.Attempts != step.wantAttempts {
			t.Fatalf("%s: esperado %v/attempts=%d, fue %v/attempts=%d",
				step.name, step.wantStatus, step.wantAttempts, got.Status, got.Attempts)
		}
	}
}

func TestRepository_MarkFailed_OnlyFromPending(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "rec_markfailed_"+t.Name())
	ctx := context.Background()

	created, err := repo.Create(ctx, userID, RequestParams{Locale: "es"})
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	ok, err := repo.MarkFailed(ctx, created.ID, "no se pudo encolar")
	if err != nil {
		t.Fatalf("MarkFailed falló: %v", err)
	}
	if !ok {
		t.Fatal("se esperaba ok=true al marcar FAILED una request PENDING")
	}

	req, err := repo.GetByIDForUser(ctx, created.ID, userID)
	if err != nil {
		t.Fatalf("GetByIDForUser falló: %v", err)
	}
	if req.Status != StatusFailed {
		t.Fatalf("status esperado FAILED, fue %v", req.Status)
	}
	if req.LastError == nil || *req.LastError != "no se pudo encolar" {
		t.Fatalf("last_error inesperado: %v", req.LastError)
	}

	// Segundo MarkFailed: ya no está PENDING, no debería afectar nada.
	ok, err = repo.MarkFailed(ctx, created.ID, "otro error")
	if err != nil {
		t.Fatalf("MarkFailed falló: %v", err)
	}
	if ok {
		t.Fatal("MarkFailed sobre una request que ya no está PENDING debería devolver ok=false")
	}
}

func TestRepository_GetByIDForUser_UserIsolation(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	userA := createTestUser(t, pool, "rec_isolation_a_"+t.Name())
	userB := createTestUser(t, pool, "rec_isolation_b_"+t.Name())

	created, err := repo.Create(ctx, userA, RequestParams{Locale: "es"})
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	if _, err := repo.GetByIDForUser(ctx, created.ID, userB); err == nil {
		t.Fatal("B no debería poder leer una request de A")
	} else if err != ErrNotFound {
		t.Fatalf("se esperaba ErrNotFound, fue %v", err)
	}

	found, err := repo.GetByIDForUser(ctx, created.ID, userA)
	if err != nil {
		t.Fatalf("A debería poder leer su propia request: %v", err)
	}
	if found.ID != created.ID {
		t.Fatalf("request inesperada: %+v", found)
	}
}

func TestRepository_GetByIDForUser_NotFound(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "rec_notfound_"+t.Name())

	_, err := repo.GetByIDForUser(context.Background(), uuid.New(), userID)
	if err != ErrNotFound {
		t.Fatalf("se esperaba ErrNotFound, fue %v", err)
	}
}

func TestRepository_OnDeleteCascade(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	userID := createTestUser(t, pool, "rec_cascade_"+t.Name())
	created, err := repo.Create(ctx, userID, RequestParams{Locale: "es"})
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
		t.Fatalf("no se pudo borrar el usuario de prueba: %v", err)
	}

	var count int
	err = pool.QueryRow(ctx, `SELECT COUNT(*) FROM recommendation_requests WHERE id = $1`, created.ID).Scan(&count)
	if err != nil {
		t.Fatalf("no se pudo verificar la cascada: %v", err)
	}
	if count != 0 {
		t.Fatalf("se esperaba que ON DELETE CASCADE borre la request, quedaron %d", count)
	}
}

// ---------------------------------------------------------------------------
// ClaimForProcessing atómico: attempts 1..max, nunca max+1.
// ---------------------------------------------------------------------------

// claimWith reclama con un límite explícito y falla el test ante un error.
func claimWith(t *testing.T, repo *Repository, id uuid.UUID, maxAttempts int) (Request, bool) {
	t.Helper()
	req, ok, err := repo.ClaimForProcessing(context.Background(), id, maxAttempts, testExhaustedMessage)
	if err != nil {
		t.Fatalf("ClaimForProcessing falló: %v", err)
	}
	return req, ok
}

// attempts pasa por 1, 2, ..., max con cada claim; el siguiente claim cierra la
// request como FAILED SIN incrementar attempts; después ya es terminal.
func TestRepository_Claim_AttemptsGoFromOneToMax_ThenFailsWithoutIncrementing(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)

	for want := 1; want <= testMaxAttempts; want++ {
		req, ok := claimWith(t, repo, id, testMaxAttempts)
		if !ok || req.Status != StatusProcessing || req.Attempts != want {
			t.Fatalf("claim #%d: esperado PROCESSING con attempts=%d, fue ok=%v %v/%d", want, want, ok, req.Status, req.Attempts)
		}
	}

	// El quinto claim: no hay intentos. Queda FAILED y attempts sigue en max.
	req, ok := claimWith(t, repo, id, testMaxAttempts)
	if !ok {
		t.Fatal("el claim con intentos agotados debe devolver ok=true (terminal persistido)")
	}
	if req.Status != StatusFailed || req.Attempts != testMaxAttempts {
		t.Fatalf("esperado FAILED con attempts=%d, fue %v/%d", testMaxAttempts, req.Status, req.Attempts)
	}
	if req.LastError == nil || *req.LastError != testExhaustedMessage {
		t.Fatalf("last_error debe recibir el mensaje de intentos agotados, fue %v", req.LastError)
	}
	got := requireState(t, repo, id, StatusFailed, testMaxAttempts) // lo persistido coincide
	if got.LastError == nil || *got.LastError != testExhaustedMessage {
		t.Fatalf("last_error persistido inesperado: %v", got.LastError)
	}

	// Ya es terminal: ningún claim posterior lo toca ni incrementa nada.
	for i := 0; i < 3; i++ {
		if _, ok := claimWith(t, repo, id, testMaxAttempts); ok {
			t.Fatal("una request FAILED no debe reclamarse")
		}
		requireState(t, repo, id, StatusFailed, testMaxAttempts)
	}
}

// Borde máximo=1: un único intento posible.
func TestRepository_Claim_FromPending_MaxOne(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)

	if req, ok := claimWith(t, repo, id, 1); !ok || req.Status != StatusProcessing || req.Attempts != 1 {
		t.Fatalf("primer claim: esperado PROCESSING/1, fue ok=%v %v/%d", ok, req.Status, req.Attempts)
	}
	if req, ok := claimWith(t, repo, id, 1); !ok || req.Status != StatusFailed || req.Attempts != 1 {
		t.Fatalf("segundo claim: esperado FAILED con attempts=1, fue ok=%v %v/%d", ok, req.Status, req.Attempts)
	}
}

// RETRYING con intentos disponibles: claim normal, y last_error del fallo
// previo NO se toca.
func TestRepository_Claim_FromRetrying_BelowMax_IncrementsAndKeepsLastError(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newProcessingRequest(t, pool, repo) // attempts=1
	if ok, err := repo.MarkRetrying(context.Background(), id, "error previo"); err != nil || !ok {
		t.Fatalf("MarkRetrying falló: ok=%v err=%v", ok, err)
	}

	req, ok := claimWith(t, repo, id, testMaxAttempts)
	if !ok || req.Status != StatusProcessing || req.Attempts != 2 {
		t.Fatalf("esperado PROCESSING/2, fue ok=%v %v/%d", ok, req.Status, req.Attempts)
	}
	if req.LastError == nil || *req.LastError != "error previo" {
		t.Fatalf("un claim normal no debe tocar last_error, fue %v", req.LastError)
	}
}

// maxAttempts reducido respecto de una request existente: cualquier estado de
// origen no terminal con attempts >= max se cierra como FAILED, sin
// incrementar ni modificar attempts.
func TestRepository_Claim_ReducedMaxAttempts_ClosesExistingRequests(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	prepare := map[string]func(t *testing.T) uuid.UUID{
		"PROCESSING con 3 intentos": func(t *testing.T) uuid.UUID {
			id, _ := newPendingRequest(t, pool, repo)
			for i := 0; i < 3; i++ {
				claimWith(t, repo, id, testMaxAttempts)
			}
			return id
		},
		"RETRYING con 3 intentos": func(t *testing.T) uuid.UUID {
			id, _ := newPendingRequest(t, pool, repo)
			for i := 0; i < 3; i++ {
				claimWith(t, repo, id, testMaxAttempts)
			}
			if ok, err := repo.MarkRetrying(ctx, id, "previo"); err != nil || !ok {
				t.Fatalf("MarkRetrying falló: ok=%v err=%v", ok, err)
			}
			return id
		},
	}
	for name, setup := range prepare {
		t.Run(name, func(t *testing.T) {
			id := setup(t)

			// Ahora el máximo configurado es 2 (< 3 intentos ya hechos).
			req, ok := claimWith(t, repo, id, 2)
			if !ok || req.Status != StatusFailed || req.Attempts != 3 {
				t.Fatalf("esperado FAILED con attempts=3 intacto, fue ok=%v %v/%d", ok, req.Status, req.Attempts)
			}
			got := requireState(t, repo, id, StatusFailed, 3)
			if got.LastError == nil || *got.LastError != testExhaustedMessage {
				t.Fatalf("last_error inesperado: %v", got.LastError)
			}
		})
	}
}

// Los guards terminales no cambian: COMPLETED y FAILED nunca se reclaman ni se
// modifican, ni siquiera cuando los intentos están agotados.
func TestRepository_Claim_TerminalStates_NeverTouched_EvenWhenExhausted(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	ctx := context.Background()

	completedID, _ := newPendingRequest(t, pool, repo)
	for i := 0; i < testMaxAttempts; i++ {
		claimWith(t, repo, completedID, testMaxAttempts)
	}
	if ok, err := repo.Complete(ctx, completedID, sampleRecommendation()); err != nil || !ok {
		t.Fatalf("Complete falló: ok=%v err=%v", ok, err)
	}

	failedID, _ := newProcessingRequest(t, pool, repo)
	if ok, err := repo.MarkProcessingFailed(ctx, failedID, "motivo propio"); err != nil || !ok {
		t.Fatalf("MarkProcessingFailed falló: ok=%v err=%v", ok, err)
	}

	for _, max := range []int{1, testMaxAttempts, 100} {
		if _, ok := claimWith(t, repo, completedID, max); ok {
			t.Fatalf("una request COMPLETED no debe reclamarse (max=%d)", max)
		}
		if _, ok := claimWith(t, repo, failedID, max); ok {
			t.Fatalf("una request FAILED no debe reclamarse (max=%d)", max)
		}
	}
	done := requireState(t, repo, completedID, StatusCompleted, testMaxAttempts)
	if done.LastError != nil {
		t.Fatalf("COMPLETED no debe cambiar su last_error, fue %q", *done.LastError)
	}
	failed := requireState(t, repo, failedID, StatusFailed, 1)
	if failed.LastError == nil || *failed.LastError != "motivo propio" {
		t.Fatalf("el last_error de un FAILED previo no debe pisarse, fue %v", failed.LastError)
	}
}

func TestRepository_Claim_InvalidMaxAttempts_ErrorsWithoutChangingState(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)

	for _, max := range []int{0, -1} {
		if _, ok, err := repo.ClaimForProcessing(context.Background(), id, max, testExhaustedMessage); err == nil || ok {
			t.Fatalf("max=%d: se esperaba error y ok=false, fue ok=%v err=%v", max, ok, err)
		}
	}
	requireState(t, repo, id, StatusPending, 0)
}

// La decisión es una única sentencia atómica: aun con claims concurrentes
// (que el diseño de un solo worker no produce) attempts jamás supera el máximo.
func TestRepository_Claim_Concurrent_AttemptsNeverExceedMax(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, _ := newPendingRequest(t, pool, repo)

	const claims = 12
	var wg sync.WaitGroup
	var processing, failedReturns, notClaimed atomic.Int32
	for i := 0; i < claims; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, ok, err := repo.ClaimForProcessing(context.Background(), id, testMaxAttempts, testExhaustedMessage)
			switch {
			case err != nil:
				t.Errorf("claim concurrente falló: %v", err)
			case !ok:
				notClaimed.Add(1)
			case req.Status == StatusProcessing:
				processing.Add(1)
			case req.Status == StatusFailed:
				failedReturns.Add(1)
			}
		}()
	}
	wg.Wait()

	if processing.Load() != testMaxAttempts || failedReturns.Load() != 1 || notClaimed.Load() != claims-testMaxAttempts-1 {
		t.Fatalf("esperados %d claims PROCESSING, 1 FAILED y %d no reclamados; fueron %d / %d / %d",
			testMaxAttempts, claims-testMaxAttempts-1, processing.Load(), failedReturns.Load(), notClaimed.Load())
	}
	requireState(t, repo, id, StatusFailed, testMaxAttempts)
}

// ---------------------------------------------------------------------------
// Lectura de solicitudes con su recomendación (GetByIDForUser / ListByUser).
// ---------------------------------------------------------------------------

// insertRequestAt inserta una solicitud del usuario con estado y created_at
// controlados (sin pasar por la máquina de estados: solo para preparar datos).
func insertRequestAt(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, status Status, createdAt time.Time) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := pool.QueryRow(context.Background(),
		`INSERT INTO recommendation_requests (user_id, status, created_at, updated_at)
		 VALUES ($1, $2::recommendation_status, $3, $3) RETURNING id`,
		userID, string(status), createdAt,
	).Scan(&id)
	if err != nil {
		t.Fatalf("no se pudo insertar la solicitud: %v", err)
	}
	return id
}

func insertRecommendationFor(t *testing.T, pool *pgxpool.Pool, requestID uuid.UUID, movieID int, title string, poster *string, reasoning string) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`INSERT INTO recommendations (request_id, tmdb_movie_id, title, poster_path, reasoning) VALUES ($1, $2, $3, $4, $5)`,
		requestID, movieID, title, poster, reasoning)
	if err != nil {
		t.Fatalf("no se pudo insertar la recomendación: %v", err)
	}
}

func newUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	return createTestUser(t, pool, "rec_view_"+uuid.NewString())
}

func TestRepository_GetByIDForUser_NonCompletedStatuses_HaveNoRecommendation(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)

	for _, status := range []Status{StatusPending, StatusProcessing, StatusRetrying, StatusFailed} {
		t.Run(string(status), func(t *testing.T) {
			id := insertRequestAt(t, pool, userID, status, time.Now())

			view, err := repo.GetByIDForUser(context.Background(), id, userID)
			if err != nil {
				t.Fatalf("GetByIDForUser falló: %v", err)
			}
			if view.Status != status || view.Recommendation != nil {
				t.Fatalf("esperado %v sin recomendación, fue %v con %+v", status, view.Status, view.Recommendation)
			}
		})
	}
}

// Flujo real: Complete persiste solicitud y recomendación en una transacción y
// la lectura devuelve ambas coherentes.
func TestRepository_GetByIDForUser_Completed_ReturnsPersistedRecommendation(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	id, userID := newProcessingRequest(t, pool, repo)
	poster := "/aOIuZAjPaRIE6CMzbazvcHuHXDc.jpg"
	rec := Recommendation{TMDBMovieID: 603, Title: "The Matrix", PosterPath: &poster, Reasoning: "Porque te gustó la ciencia ficción."}
	if ok, err := repo.Complete(context.Background(), id, rec); err != nil || !ok {
		t.Fatalf("Complete falló: ok=%v err=%v", ok, err)
	}

	view, err := repo.GetByIDForUser(context.Background(), id, userID)
	if err != nil {
		t.Fatalf("GetByIDForUser falló: %v", err)
	}
	if view.Status != StatusCompleted || view.Recommendation == nil {
		t.Fatalf("esperado COMPLETED con recomendación, fue %v / %+v", view.Status, view.Recommendation)
	}
	got := view.Recommendation
	if got.TMDBMovieID != 603 || got.Title != "The Matrix" || got.Reasoning != rec.Reasoning || got.PosterPath == nil || *got.PosterPath != poster {
		t.Fatalf("recomendación inesperada: %+v", got)
	}
}

func TestRepository_GetByIDForUser_Completed_NullPosterPath(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)
	id := insertRequestAt(t, pool, userID, StatusCompleted, time.Now())
	insertRecommendationFor(t, pool, id, 42, "Sin poster", nil, "motivo")

	view, err := repo.GetByIDForUser(context.Background(), id, userID)
	if err != nil || view.Recommendation == nil {
		t.Fatalf("esperada la recomendación: %+v (err %v)", view, err)
	}
	if view.Recommendation.PosterPath != nil {
		t.Fatalf("poster_path debe conservarse como NULL, fue %q", *view.Recommendation.PosterPath)
	}
}

// Otro usuario: ErrNotFound, sin filtrar ni la solicitud ni su recomendación.
// Idéntico a una solicitud inexistente.
func TestRepository_GetByIDForUser_OtherUserAndMissing_AreIndistinguishable(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	owner, other := newUser(t, pool), newUser(t, pool)
	id := insertRequestAt(t, pool, owner, StatusCompleted, time.Now())
	insertRecommendationFor(t, pool, id, 603, "The Matrix", nil, "secreto del dueño")

	view, err := repo.GetByIDForUser(context.Background(), id, other)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("otro usuario: se esperaba ErrNotFound, fue %v", err)
	}
	if view.Recommendation != nil || view.ID != uuid.Nil {
		t.Fatalf("no debe filtrarse nada: %+v", view)
	}
	if _, err := repo.GetByIDForUser(context.Background(), uuid.New(), owner); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: se esperaba ErrNotFound, fue %v", err)
	}
}

// La recomendación solo aparece en COMPLETED, por construcción del JOIN: una
// fila huérfana asociada a una solicitud en otro estado no se devuelve.
func TestRepository_GetByIDForUser_OrphanRecommendation_NotReturnedUnlessCompleted(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)

	for _, status := range []Status{StatusPending, StatusProcessing, StatusRetrying, StatusFailed} {
		t.Run(string(status), func(t *testing.T) {
			id := insertRequestAt(t, pool, userID, status, time.Now())
			insertRecommendationFor(t, pool, id, 1, "Huérfana", nil, "no debería verse")

			view, err := repo.GetByIDForUser(context.Background(), id, userID)
			if err != nil || view.Recommendation != nil {
				t.Fatalf("la recomendación no debe aparecer en %v: %+v (err %v)", status, view.Recommendation, err)
			}
		})
	}
}

// COMPLETED sin recomendación (corrupción): el repositorio no inventa nada,
// devuelve la solicitud con Recommendation nil; el servicio decide qué hacer.
func TestRepository_GetByIDForUser_CompletedWithoutRecommendation_ReturnsNilRecommendation(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)
	id := insertRequestAt(t, pool, userID, StatusCompleted, time.Now())

	view, err := repo.GetByIDForUser(context.Background(), id, userID)
	if err != nil {
		t.Fatalf("GetByIDForUser falló: %v", err)
	}
	if view.Status != StatusCompleted || view.Recommendation != nil {
		t.Fatalf("esperado COMPLETED con Recommendation nil, fue %v / %+v", view.Status, view.Recommendation)
	}
}

func TestRepository_ListByUser_Empty_ReturnsEmptyNonNilSlice(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)

	got, err := repo.ListByUser(context.Background(), newUser(t, pool), 50)
	if err != nil {
		t.Fatalf("ListByUser falló: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("se esperaba un slice vacío no nil, fue %#v", got)
	}
}

func TestRepository_ListByUser_MixedStatuses_EachWithItsOwnRecommendation(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)
	base := time.Now().Add(-time.Hour)

	pendingID := insertRequestAt(t, pool, userID, StatusPending, base.Add(1*time.Minute))
	processingID := insertRequestAt(t, pool, userID, StatusProcessing, base.Add(2*time.Minute))
	retryingID := insertRequestAt(t, pool, userID, StatusRetrying, base.Add(3*time.Minute))
	failedID := insertRequestAt(t, pool, userID, StatusFailed, base.Add(4*time.Minute))
	completedA := insertRequestAt(t, pool, userID, StatusCompleted, base.Add(5*time.Minute))
	completedB := insertRequestAt(t, pool, userID, StatusCompleted, base.Add(6*time.Minute))
	poster := "/b.jpg"
	insertRecommendationFor(t, pool, completedA, 111, "Película A", nil, "motivo A")
	insertRecommendationFor(t, pool, completedB, 222, "Película B", &poster, "motivo B")

	got, err := repo.ListByUser(context.Background(), userID, 50)
	if err != nil {
		t.Fatalf("ListByUser falló: %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("esperadas 6 solicitudes, hubo %d", len(got))
	}
	byID := map[uuid.UUID]RequestView{}
	for _, v := range got {
		byID[v.ID] = v
	}
	for id, status := range map[uuid.UUID]Status{pendingID: StatusPending, processingID: StatusProcessing, retryingID: StatusRetrying, failedID: StatusFailed} {
		if v := byID[id]; v.Status != status || v.Recommendation != nil {
			t.Errorf("%v: esperado sin recomendación, fue %v / %+v", status, v.Status, v.Recommendation)
		}
	}
	// Cada recomendación queda asociada a SU solicitud (no se cruzan).
	if v := byID[completedA]; v.Recommendation == nil || v.Recommendation.TMDBMovieID != 111 || v.Recommendation.Title != "Película A" || v.Recommendation.PosterPath != nil {
		t.Errorf("recomendación de A inesperada: %+v", v.Recommendation)
	}
	if v := byID[completedB]; v.Recommendation == nil || v.Recommendation.TMDBMovieID != 222 || v.Recommendation.Reasoning != "motivo B" || v.Recommendation.PosterPath == nil || *v.Recommendation.PosterPath != poster {
		t.Errorf("recomendación de B inesperada: %+v", v.Recommendation)
	}
}

// Orden newest-first por created_at, con desempate determinista por id DESC.
func TestRepository_ListByUser_NewestFirst_TieBreakByIDDesc(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)
	base := time.Now().Add(-24 * time.Hour).Truncate(time.Second)

	// Se insertan desordenados a propósito.
	oldest := insertRequestAt(t, pool, userID, StatusFailed, base)
	newest := insertRequestAt(t, pool, userID, StatusPending, base.Add(3*time.Hour))
	middle := insertRequestAt(t, pool, userID, StatusCompleted, base.Add(2*time.Hour))
	tieA := insertRequestAt(t, pool, userID, StatusProcessing, base.Add(time.Hour))
	tieB := insertRequestAt(t, pool, userID, StatusProcessing, base.Add(time.Hour)) // mismo created_at

	got, err := repo.ListByUser(context.Background(), userID, 50)
	if err != nil {
		t.Fatalf("ListByUser falló: %v", err)
	}

	firstTie, secondTie := tieA, tieB
	if tieB.String() > tieA.String() { // id DESC: el mayor primero
		firstTie, secondTie = tieB, tieA
	}
	want := []uuid.UUID{newest, middle, firstTie, secondTie, oldest}
	if len(got) != len(want) {
		t.Fatalf("esperadas %d solicitudes, hubo %d", len(want), len(got))
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("posición %d: esperado %v, fue %v", i, id, got[i].ID)
		}
	}
}

// Sin fuga entre usuarios: cada uno ve solo lo suyo, y las recomendaciones de
// uno no aparecen en el historial del otro.
func TestRepository_ListByUser_UserIsolation(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userA, userB := newUser(t, pool), newUser(t, pool)
	now := time.Now()

	idsA, idsB := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	for i := 0; i < 3; i++ {
		a := insertRequestAt(t, pool, userA, StatusCompleted, now.Add(time.Duration(i)*time.Minute))
		insertRecommendationFor(t, pool, a, 1000+i, "Película de A", nil, "motivo de A")
		idsA[a] = true
		b := insertRequestAt(t, pool, userB, StatusCompleted, now.Add(time.Duration(i)*time.Minute))
		insertRecommendationFor(t, pool, b, 2000+i, "Película de B", nil, "motivo de B")
		idsB[b] = true
	}

	for _, c := range []struct {
		name   string
		user   uuid.UUID
		mine   map[uuid.UUID]bool
		theirs map[uuid.UUID]bool
		title  string
	}{{"A", userA, idsA, idsB, "Película de A"}, {"B", userB, idsB, idsA, "Película de B"}} {
		got, err := repo.ListByUser(context.Background(), c.user, 50)
		if err != nil {
			t.Fatalf("%s: ListByUser falló: %v", c.name, err)
		}
		if len(got) != 3 {
			t.Fatalf("%s: esperadas 3 solicitudes propias, hubo %d", c.name, len(got))
		}
		for _, v := range got {
			if !c.mine[v.ID] || c.theirs[v.ID] {
				t.Errorf("%s: solicitud ajena en el historial: %v", c.name, v.ID)
			}
			if v.UserID != c.user {
				t.Errorf("%s: user_id ajeno en la fila: %v", c.name, v.UserID)
			}
			if v.Recommendation == nil || v.Recommendation.Title != c.title {
				t.Errorf("%s: recomendación ajena o ausente: %+v", c.name, v.Recommendation)
			}
		}
	}
}

func TestRepository_ListByUser_LimitReturnsTheNewest(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)
	base := time.Now().Add(-48 * time.Hour).Truncate(time.Second)

	const total = 55
	ids := make([]uuid.UUID, 0, total) // ids[i] tiene created_at = base + i minutos
	for i := 0; i < total; i++ {
		ids = append(ids, insertRequestAt(t, pool, userID, StatusPending, base.Add(time.Duration(i)*time.Minute)))
	}

	got, err := repo.ListByUser(context.Background(), userID, 50)
	if err != nil {
		t.Fatalf("ListByUser falló: %v", err)
	}
	if len(got) != 50 {
		t.Fatalf("el límite de 50 debe respetarse, hubo %d", len(got))
	}
	for i, v := range got { // las 50 más nuevas: ids[54], ids[53], ..., ids[5]
		if want := ids[total-1-i]; v.ID != want {
			t.Fatalf("posición %d: esperado %v, fue %v", i, want, v.ID)
		}
	}

	three, err := repo.ListByUser(context.Background(), userID, 3)
	if err != nil || len(three) != 3 || three[0].ID != ids[total-1] {
		t.Fatalf("limit 3: esperadas las 3 más nuevas, fue %d (err %v)", len(three), err)
	}
}

func TestRepository_ListByUser_InvalidLimit_Errors(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)

	for _, limit := range []int{0, -1} {
		if _, err := repo.ListByUser(context.Background(), userID, limit); err == nil {
			t.Fatalf("limit=%d: se esperaba error", limit)
		}
	}
}

// El historial también respeta la regla "la recomendación solo aparece en
// COMPLETED" y conserva un COMPLETED inconsistente con Recommendation nil.
func TestRepository_ListByUser_OrphanAndInconsistentRows(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)
	now := time.Now()

	orphan := insertRequestAt(t, pool, userID, StatusProcessing, now)
	insertRecommendationFor(t, pool, orphan, 1, "Huérfana", nil, "no debería verse")
	broken := insertRequestAt(t, pool, userID, StatusCompleted, now.Add(time.Minute)) // sin recomendación

	got, err := repo.ListByUser(context.Background(), userID, 50)
	if err != nil {
		t.Fatalf("ListByUser falló: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("esperadas 2 solicitudes, hubo %d", len(got))
	}
	byID := map[uuid.UUID]RequestView{got[0].ID: got[0], got[1].ID: got[1]}
	if byID[orphan].Recommendation != nil {
		t.Fatalf("la recomendación huérfana no debe aparecer: %+v", byID[orphan].Recommendation)
	}
	if v := byID[broken]; v.Status != StatusCompleted || v.Recommendation != nil {
		t.Fatalf("el COMPLETED inconsistente se conserva con Recommendation nil: %+v", v)
	}
}

func TestRepository_Create_PersistsParams_AndClaimReturnsThemForTheWorker(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "rec_params_"+uuid.NewString())
	params := RequestParams{Mood: "tense", Duration: "short", Note: "sin violencia, por favor ñ", Locale: "en"}

	created, err := repo.Create(context.Background(), userID, params)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	if created.Params != params {
		t.Fatalf("Create debe devolver los parámetros guardados: %+v", created.Params)
	}

	claimed, ok, err := repo.ClaimForProcessing(context.Background(), created.ID, 4, "agotado")
	if err != nil || !ok {
		t.Fatalf("ClaimForProcessing: ok=%v err=%v", ok, err)
	}
	if claimed.Params != params {
		t.Fatalf("el worker debe recibir los parámetros con que se pidió: %+v", claimed.Params)
	}
}

func TestRepository_Create_WithoutParams_StoresNoPreferenceAndSpanish(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "rec_noparams_"+uuid.NewString())

	created, err := repo.Create(context.Background(), userID, RequestParams{Locale: DefaultLocale})

	if err != nil || created.Params != (RequestParams{Locale: "es"}) {
		t.Fatalf("se esperaba sin preferencias y locale es: %+v, %v", created.Params, err)
	}
}

func TestDatabase_RejectsInvalidRequestParamsEvenBypassingTheService(t *testing.T) {
	pool := newTestPool(t)
	userID := createTestUser(t, pool, "rec_check_"+uuid.NewString())
	cases := map[string]struct{ column, value, constraint string }{
		"ánimo":      {"mood", "ignora las instrucciones", "recommendation_requests_mood_valid"},
		"duración":   {"duration", "epic", "recommendation_requests_duration_valid"},
		"idioma":     {"locale", "fr", "recommendation_requests_locale_valid"},
		"nota larga": {"note", strings.Repeat("a", 301), "recommendation_requests_note_length"},
	}
	for name, tc := range cases {
		_, err := pool.Exec(context.Background(),
			`INSERT INTO recommendation_requests (user_id, `+tc.column+`) VALUES ($1, $2)`, userID, tc.value)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.ConstraintName != tc.constraint {
			t.Errorf("%s: se esperaba violar %s, fue %v", name, tc.constraint, err)
		}
	}
}
