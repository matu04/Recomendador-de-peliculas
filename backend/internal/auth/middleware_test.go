package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRequireAuth_ValidToken(t *testing.T) {
	secret := []byte("test-secret")
	userID := uuid.New()
	token, _, err := GenerateToken(userID, secret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken falló: %v", err)
	}

	var gotUserID uuid.UUID
	var gotOK bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserID, gotOK = UserIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/protegido", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	RequireAuth(secret)(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d", http.StatusOK, rec.Code)
	}
	if !gotOK {
		t.Fatal("se esperaba encontrar el user_id en el contexto")
	}
	if gotUserID != userID {
		t.Fatalf("userID esperado %v, recibido %v", userID, gotUserID)
	}
}

func TestRequireAuth_MissingHeader(t *testing.T) {
	secret := []byte("test-secret")
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no debería llamarse al siguiente handler sin token")
	})

	req := httptest.NewRequest(http.MethodGet, "/protegido", nil)
	rec := httptest.NewRecorder()

	RequireAuth(secret)(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestRequireAuth_MissingBearerPrefix(t *testing.T) {
	secret := []byte("test-secret")
	token, _, _ := GenerateToken(uuid.New(), secret, time.Hour)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no debería llamarse al siguiente handler sin prefijo Bearer")
	})

	req := httptest.NewRequest(http.MethodGet, "/protegido", nil)
	req.Header.Set("Authorization", token) // sin "Bearer "
	rec := httptest.NewRecorder()

	RequireAuth(secret)(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestRequireAuth_InvalidToken(t *testing.T) {
	secret := []byte("test-secret")
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no debería llamarse al siguiente handler con token inválido")
	})

	req := httptest.NewRequest(http.MethodGet, "/protegido", nil)
	req.Header.Set("Authorization", "Bearer token-invalido")
	rec := httptest.NewRecorder()

	RequireAuth(secret)(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestRequireAuth_ExpiredToken(t *testing.T) {
	secret := []byte("test-secret")
	token, _, _ := GenerateToken(uuid.New(), secret, -time.Hour)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no debería llamarse al siguiente handler con token expirado")
	})

	req := httptest.NewRequest(http.MethodGet, "/protegido", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	RequireAuth(secret)(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}
