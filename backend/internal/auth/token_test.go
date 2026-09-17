package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestGenerateAndParseToken(t *testing.T) {
	secret := []byte("test-secret")
	userID := uuid.New()

	token, expiresAt, err := GenerateToken(userID, secret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken falló: %v", err)
	}
	if expiresAt.Before(time.Now()) {
		t.Fatal("expiresAt debería estar en el futuro")
	}

	parsedID, err := ParseToken(token, secret)
	if err != nil {
		t.Fatalf("ParseToken falló: %v", err)
	}
	if parsedID != userID {
		t.Fatalf("userID esperado %v, recibido %v", userID, parsedID)
	}
}

func TestParseToken_Expired(t *testing.T) {
	secret := []byte("test-secret")
	token, _, err := GenerateToken(uuid.New(), secret, -time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken falló: %v", err)
	}

	_, err = ParseToken(token, secret)
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("se esperaba ErrInvalidToken, recibido: %v", err)
	}
}

func TestParseToken_WrongSecret(t *testing.T) {
	token, _, err := GenerateToken(uuid.New(), []byte("secret-correcto"), time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken falló: %v", err)
	}

	_, err = ParseToken(token, []byte("secret-incorrecto"))
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("se esperaba ErrInvalidToken, recibido: %v", err)
	}
}

func TestParseToken_UnexpectedAlgorithm(t *testing.T) {
	claims := jwt.RegisteredClaims{
		Subject:   uuid.New().String(),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
	// Firmado con "none" simula un intento de confusión de algoritmo.
	token := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	tokenString, err := token.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("no se pudo firmar token de prueba: %v", err)
	}

	_, err = ParseToken(tokenString, []byte("cualquier-secret"))
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("se esperaba ErrInvalidToken, recibido: %v", err)
	}
}

func TestParseToken_Malformed(t *testing.T) {
	_, err := ParseToken("esto-no-es-un-jwt", []byte("secret"))
	if !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("se esperaba ErrInvalidToken, recibido: %v", err)
	}
}
