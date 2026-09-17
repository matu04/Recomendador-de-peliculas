package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"backend/internal/users"
)

const (
	minUsernameLen = 3
	maxUsernameLen = 32
	minPasswordLen = 8
	maxPasswordLen = 128
)

var (
	ErrInvalidInput       = errors.New("username o password no cumplen los requisitos")
	ErrInvalidCredentials = errors.New("credenciales inválidas")
)

// userRepository es la interfaz mínima que auth.Service necesita de la
// persistencia de usuarios. Se define del lado consumidor (este paquete)
// para poder testear el Service con un fake, sin depender de PostgreSQL.
// *users.Repository la satisface sin cambios.
type userRepository interface {
	Create(ctx context.Context, username, passwordHash string) (users.User, error)
	FindByUsername(ctx context.Context, username string) (users.User, error)
}

type Service struct {
	repo   userRepository
	secret []byte
	ttl    time.Duration
}

func NewService(repo userRepository, secret []byte, ttl time.Duration) *Service {
	return &Service{repo: repo, secret: secret, ttl: ttl}
}

func (s *Service) Register(ctx context.Context, username, password string) (users.User, error) {
	if !validUsername(username) || !validPassword(password) {
		return users.User{}, ErrInvalidInput
	}

	hash, err := HashPassword(password)
	if err != nil {
		return users.User{}, fmt.Errorf("hasheando contraseña: %w", err)
	}

	return s.repo.Create(ctx, username, hash)
}

func (s *Service) Login(ctx context.Context, username, password string) (token string, expiresAt time.Time, err error) {
	// Un username o password fuera de los límites de longitud nunca pudo
	// haber sido registrado (Register exige los mismos límites), así que se
	// rechaza antes de tocar la base o ejecutar Argon2id, sin distinguir esta
	// respuesta de cualquier otra combinación de credenciales inválidas.
	if !validUsername(username) || !validPassword(password) {
		return "", time.Time{}, ErrInvalidCredentials
	}

	user, err := s.repo.FindByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, users.ErrNotFound) {
			VerifyAgainstDummy(password)
			return "", time.Time{}, ErrInvalidCredentials
		}
		return "", time.Time{}, err
	}

	ok, err := VerifyPassword(user.PasswordHash, password)
	if err != nil {
		return "", time.Time{}, err
	}
	if !ok {
		return "", time.Time{}, ErrInvalidCredentials
	}

	return GenerateToken(user.ID, s.secret, s.ttl)
}

func validUsername(username string) bool {
	return len(username) >= minUsernameLen && len(username) <= maxUsernameLen
}

func validPassword(password string) bool {
	return len(password) >= minPasswordLen && len(password) <= maxPasswordLen
}
