//go:build integration

package recommendations

import (
	"context"
	"os"
	"sync"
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
	return u.ID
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

func TestRepository_ClaimForProcessing_AlreadyClaimed(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "rec_claim_twice_"+t.Name())
	ctx := context.Background()

	created, err := repo.Create(ctx, userID)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	if _, ok, err := repo.ClaimForProcessing(ctx, created.ID); err != nil || !ok {
		t.Fatalf("primer claim debería tener éxito: ok=%v err=%v", ok, err)
	}

	_, ok, err := repo.ClaimForProcessing(ctx, created.ID)
	if err != nil {
		t.Fatalf("segundo claim no debería fallar con error: %v", err)
	}
	if ok {
		t.Fatal("segundo claim sobre una request ya PROCESSING debería devolver ok=false")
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

func TestRepository_ClaimForProcessing_ConcurrentClaims_OnlyOneWins(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := createTestUser(t, pool, "rec_concurrent_"+t.Name())
	ctx := context.Background()

	created, err := repo.Create(ctx, userID)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	const attempts = 10
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, ok, err := repo.ClaimForProcessing(ctx, created.ID)
			if err != nil {
				t.Errorf("claim concurrente falló: %v", err)
				return
			}
			if ok {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if wins != 1 {
		t.Fatalf("se esperaba exactamente 1 claim ganador de %d intentos concurrentes, hubo %d", attempts, wins)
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
