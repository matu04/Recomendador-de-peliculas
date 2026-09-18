//go:build integration

package recommendations

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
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
	req, err := repo.Create(context.Background(), userID)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	return req.ID, userID
}

// newProcessingRequest devuelve una request en PROCESSING con attempts=1.
func newProcessingRequest(t *testing.T, pool *pgxpool.Pool, repo *Repository) (requestID, userID uuid.UUID) {
	t.Helper()
	requestID, userID = newPendingRequest(t, pool, repo)
	if _, ok, err := repo.ClaimForProcessing(context.Background(), requestID); err != nil || !ok {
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

	req, err := repo.Create(context.Background(), userID)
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

	created, err := repo.Create(ctx, userID)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	claimed, ok, err := repo.ClaimForProcessing(ctx, created.ID)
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

	claimed, ok, err := repo.ClaimForProcessing(ctx, id)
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

	claimed, ok, err := repo.ClaimForProcessing(ctx, id)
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
		_, ok, err := repo.ClaimForProcessing(ctx, id)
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

	_, ok, err := repo.ClaimForProcessing(context.Background(), uuid.New())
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
			_, ok, err := repo.ClaimForProcessing(ctx, id)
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
	if _, ok, err := repo.ClaimForProcessing(ctx, id); err != nil || !ok {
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
		{"claim inicial", func() (bool, error) { _, ok, err := repo.ClaimForProcessing(ctx, id); return ok, err }, StatusProcessing, 1},
		{"fallo temporal", func() (bool, error) { return repo.MarkRetrying(ctx, id, "429") }, StatusRetrying, 1},
		{"segundo intento", func() (bool, error) { _, ok, err := repo.ClaimForProcessing(ctx, id); return ok, err }, StatusProcessing, 2},
		{"recuperación tras crash", func() (bool, error) { _, ok, err := repo.ClaimForProcessing(ctx, id); return ok, err }, StatusProcessing, 3},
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

	created, err := repo.Create(ctx, userID)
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

	created, err := repo.Create(ctx, userA)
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
	created, err := repo.Create(ctx, userID)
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
