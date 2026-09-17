package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

const (
	argon2Time    = 3
	argon2Memory  = 64 * 1024 // KiB (64 MiB), perfil RFC 9106 de recursos limitados
	argon2Threads = 4
	argon2KeyLen  = 32
	saltLen       = 16
)

// Límites de cordura para los parámetros que se decodifican desde un hash
// almacenado (formato PHC). No exigen igualdad con las constantes actuales
// -para permitir evolucionar los parámetros a futuro- pero evitan que un
// password_hash corrupto o manipulado fuerce una llamada a argon2.IDKey con
// valores absurdos (ej. una asignación de memoria cercana al límite de
// uint32, que podría agotar la memoria del proceso).
const (
	minArgon2Time    = 1
	maxArgon2Time    = 10
	minArgon2Memory  = 8 * 1024   // 8 MiB
	maxArgon2Memory  = 256 * 1024 // 256 MiB
	minArgon2Threads = 1
	maxArgon2Threads = 16
	minSaltLen       = 8
	maxSaltLen       = 64
	minHashLen       = 16
	maxHashLen       = 64
)

var errInvalidHashFormat = errors.New("formato de hash inválido")

// dummyHash se calcula una única vez y se usa para comparar con un costo
// equivalente al de una verificación real cuando el usuario no existe, y así
// no filtrar por tiempo de respuesta si un username está o no registrado.
var dummyHash = sync.OnceValue(func() string {
	hash, err := HashPassword("contraseña-dummy-para-timing")
	if err != nil {
		panic(fmt.Sprintf("no se pudo generar el hash dummy: %v", err))
	}
	return hash
})

func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generando salt: %w", err)
	}

	hash := argon2.IDKey([]byte(password), salt, argon2Time, argon2Memory, argon2Threads, argon2KeyLen)

	encoded := fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argon2Memory, argon2Time, argon2Threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	)
	return encoded, nil
}

func VerifyPassword(encodedHash, password string) (bool, error) {
	_, memory, iterations, parallelism, salt, hash, err := decodeHash(encodedHash)
	if err != nil {
		return false, err
	}

	computed := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, uint32(len(hash)))

	return subtle.ConstantTimeCompare(hash, computed) == 1, nil
}

// VerifyAgainstDummy ejecuta una comparación Argon2id con costo equivalente
// al de una verificación real, sin depender de un hash de usuario existente.
// Se usa en el flujo de login cuando el username no existe, para reducir la
// diferencia de tiempo de respuesta frente al caso de contraseña incorrecta.
func VerifyAgainstDummy(password string) {
	_, _ = VerifyPassword(dummyHash(), password)
}

func decodeHash(encodedHash string) (version int, memory, iterations uint32, parallelism uint8, salt, hash []byte, err error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return 0, 0, 0, 0, nil, nil, errInvalidHashFormat
	}

	if _, err = fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return 0, 0, 0, 0, nil, nil, errInvalidHashFormat
	}

	if _, err = fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return 0, 0, 0, 0, nil, nil, errInvalidHashFormat
	}

	salt, err = base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return 0, 0, 0, 0, nil, nil, errInvalidHashFormat
	}

	hash, err = base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return 0, 0, 0, 0, nil, nil, errInvalidHashFormat
	}

	if err := validateParams(version, memory, iterations, parallelism, salt, hash); err != nil {
		return 0, 0, 0, 0, nil, nil, err
	}

	return version, memory, iterations, parallelism, salt, hash, nil
}

func validateParams(version int, memory, iterations uint32, parallelism uint8, salt, hash []byte) error {
	if version != argon2.Version {
		return errInvalidHashFormat
	}
	if iterations < minArgon2Time || iterations > maxArgon2Time {
		return errInvalidHashFormat
	}
	if memory < minArgon2Memory || memory > maxArgon2Memory {
		return errInvalidHashFormat
	}
	if parallelism < minArgon2Threads || parallelism > maxArgon2Threads {
		return errInvalidHashFormat
	}
	if len(salt) < minSaltLen || len(salt) > maxSaltLen {
		return errInvalidHashFormat
	}
	if len(hash) < minHashLen || len(hash) > maxHashLen {
		return errInvalidHashFormat
	}
	return nil
}
