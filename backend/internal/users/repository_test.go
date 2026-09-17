//go:build integration

package users

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func newTestRepository(t *testing.T) *Repository {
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

	return NewRepository(pool)
}

func TestRepository_CreateAndFindByUsername(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()

	username := "test_user_" + t.Name()
	created, err := repo.Create(ctx, username, "hash-de-prueba")
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	if created.Username != username {
		t.Fatalf("username esperado %q, recibido %q", username, created.Username)
	}

	found, err := repo.FindByUsername(ctx, username)
	if err != nil {
		t.Fatalf("FindByUsername falló: %v", err)
	}
	if found.ID != created.ID {
		t.Fatalf("ID esperado %v, recibido %v", created.ID, found.ID)
	}
}

func TestRepository_CreateDuplicateUsername(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()

	username := "test_dup_user_" + t.Name()
	if _, err := repo.Create(ctx, username, "hash-de-prueba"); err != nil {
		t.Fatalf("primer Create falló: %v", err)
	}

	_, err := repo.Create(ctx, username, "otro-hash")
	if !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("se esperaba ErrUsernameTaken, recibido: %v", err)
	}
}

func TestRepository_FindByUsername_NotFound(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()

	_, err := repo.FindByUsername(ctx, "usuario_que_no_existe_xyz")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("se esperaba ErrNotFound, recibido: %v", err)
	}
}
