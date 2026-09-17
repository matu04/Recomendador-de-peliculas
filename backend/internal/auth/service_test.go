package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/users"
)

type fakeUserRepository struct {
	byUsername          map[string]users.User
	findByUsernameCalls int
}

func newFakeUserRepository() *fakeUserRepository {
	return &fakeUserRepository{byUsername: make(map[string]users.User)}
}

func (f *fakeUserRepository) Create(ctx context.Context, username, passwordHash string) (users.User, error) {
	if _, exists := f.byUsername[username]; exists {
		return users.User{}, users.ErrUsernameTaken
	}
	u := users.User{
		ID:           uuid.New(),
		Username:     username,
		PasswordHash: passwordHash,
		CreatedAt:    time.Now(),
	}
	f.byUsername[username] = u
	return u, nil
}

func (f *fakeUserRepository) FindByUsername(ctx context.Context, username string) (users.User, error) {
	f.findByUsernameCalls++
	u, ok := f.byUsername[username]
	if !ok {
		return users.User{}, users.ErrNotFound
	}
	return u, nil
}

func newTestService(repo userRepository) *Service {
	return NewService(repo, []byte("test-secret"), time.Hour)
}

func TestService_Register_Success(t *testing.T) {
	svc := newTestService(newFakeUserRepository())

	u, err := svc.Register(context.Background(), "mateo", "clave-segura-123")
	if err != nil {
		t.Fatalf("Register falló: %v", err)
	}
	if u.Username != "mateo" {
		t.Fatalf("username esperado mateo, recibido %q", u.Username)
	}
	if u.PasswordHash == "clave-segura-123" {
		t.Fatal("el password_hash no debería ser la contraseña en texto plano")
	}
}

func TestService_Register_DuplicateUsername(t *testing.T) {
	repo := newFakeUserRepository()
	svc := newTestService(repo)
	ctx := context.Background()

	if _, err := svc.Register(ctx, "mateo", "clave-segura-123"); err != nil {
		t.Fatalf("primer Register falló: %v", err)
	}

	_, err := svc.Register(ctx, "mateo", "otra-clave-123")
	if !errors.Is(err, users.ErrUsernameTaken) {
		t.Fatalf("se esperaba ErrUsernameTaken, recibido: %v", err)
	}
}

func TestService_Register_InvalidInput(t *testing.T) {
	svc := newTestService(newFakeUserRepository())
	ctx := context.Background()

	cases := []struct {
		name     string
		username string
		password string
	}{
		{"username muy corto", "ab", "clave-segura-123"},
		{"password muy corta", "mateo", "corta"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := svc.Register(ctx, c.username, c.password)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("se esperaba ErrInvalidInput, recibido: %v", err)
			}
		})
	}
}

func TestService_Login_Success(t *testing.T) {
	repo := newFakeUserRepository()
	svc := newTestService(repo)
	ctx := context.Background()

	if _, err := svc.Register(ctx, "mateo", "clave-segura-123"); err != nil {
		t.Fatalf("Register falló: %v", err)
	}

	token, expiresAt, err := svc.Login(ctx, "mateo", "clave-segura-123")
	if err != nil {
		t.Fatalf("Login falló: %v", err)
	}
	if token == "" {
		t.Fatal("se esperaba un token no vacío")
	}
	if expiresAt.Before(time.Now()) {
		t.Fatal("expiresAt debería estar en el futuro")
	}
}

func TestService_Login_WrongPassword(t *testing.T) {
	repo := newFakeUserRepository()
	svc := newTestService(repo)
	ctx := context.Background()

	if _, err := svc.Register(ctx, "mateo", "clave-segura-123"); err != nil {
		t.Fatalf("Register falló: %v", err)
	}

	_, _, err := svc.Login(ctx, "mateo", "clave-incorrecta")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("se esperaba ErrInvalidCredentials, recibido: %v", err)
	}
}

func TestService_Login_UnknownUsername(t *testing.T) {
	svc := newTestService(newFakeUserRepository())

	_, _, err := svc.Login(context.Background(), "no-existe", "cualquier-clave")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("se esperaba ErrInvalidCredentials, recibido: %v", err)
	}
}

func TestService_Login_InvalidLengthInput(t *testing.T) {
	cases := []struct {
		name     string
		username string
		password string
	}{
		{"username muy corto", "ab", "clave-segura-123"},
		{"username muy largo", string(make([]byte, maxUsernameLen+1)), "clave-segura-123"},
		{"password muy corta", "mateo", "corta"},
		{"password muy larga", "mateo", string(make([]byte, maxPasswordLen+1))},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := newFakeUserRepository()
			svc := newTestService(repo)

			_, _, err := svc.Login(context.Background(), c.username, c.password)
			if !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("se esperaba ErrInvalidCredentials, recibido: %v", err)
			}
			if repo.findByUsernameCalls != 0 {
				t.Fatalf("no se esperaba ninguna consulta al repositorio, hubo %d", repo.findByUsernameCalls)
			}
		})
	}
}
