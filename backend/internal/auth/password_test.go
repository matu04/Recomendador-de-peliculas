package auth

import (
	"encoding/base64"
	"fmt"
	"testing"

	"golang.org/x/crypto/argon2"
)

// buildHash arma un string PHC calculando el hash real vía argon2.IDKey.
// Solo debe usarse con parámetros que la librería acepta sin panic (por
// ejemplo, time/threads >= 1) — sirve para confirmar que parámetros válidos
// pero distintos de las constantes actuales igual verifican correctamente.
func buildHash(version int, memory, iterations uint32, parallelism uint8, salt []byte, hashLen uint32, password string) string {
	hash := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, hashLen)
	return buildHashRaw(version, memory, iterations, parallelism, salt, hash)
}

// buildHashRaw arma un string PHC con bytes de hash arbitrarios (sin invocar
// argon2.IDKey). Se usa para simular hashes corruptos o manipulados con
// parámetros fuera de rango, algunos de los cuales harían panic si se
// intentara calcularlos realmente (ej. time=0) — exactamente el tipo de
// entrada que decodeHash debe rechazar antes de llegar a IDKey.
func buildHashRaw(version int, memory, iterations uint32, parallelism uint8, salt, hash []byte) string {
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		version, memory, iterations, parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	)
}

var dummyHashBytes = make([]byte, 32)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("una-clave-segura-123")
	if err != nil {
		t.Fatalf("HashPassword falló: %v", err)
	}

	ok, err := VerifyPassword(hash, "una-clave-segura-123")
	if err != nil {
		t.Fatalf("VerifyPassword falló: %v", err)
	}
	if !ok {
		t.Fatal("se esperaba que la contraseña correcta verificara OK")
	}
}

func TestVerifyPassword_WrongPassword(t *testing.T) {
	hash, err := HashPassword("una-clave-segura-123")
	if err != nil {
		t.Fatalf("HashPassword falló: %v", err)
	}

	ok, err := VerifyPassword(hash, "otra-clave-distinta")
	if err != nil {
		t.Fatalf("VerifyPassword falló: %v", err)
	}
	if ok {
		t.Fatal("se esperaba que una contraseña incorrecta no verificara")
	}
}

func TestHashPassword_DifferentSaltsProduceDifferentHashes(t *testing.T) {
	hash1, err := HashPassword("misma-clave")
	if err != nil {
		t.Fatalf("HashPassword falló: %v", err)
	}
	hash2, err := HashPassword("misma-clave")
	if err != nil {
		t.Fatalf("HashPassword falló: %v", err)
	}

	if hash1 == hash2 {
		t.Fatal("se esperaba que dos hashes de la misma contraseña difieran (salts distintos)")
	}
}

func TestVerifyPassword_MalformedHash(t *testing.T) {
	_, err := VerifyPassword("esto-no-es-un-hash-valido", "cualquier-cosa")
	if err == nil {
		t.Fatal("se esperaba un error con un hash malformado")
	}
}

func TestVerifyPassword_MalformedHash_WrongPartsCount(t *testing.T) {
	_, err := VerifyPassword("$argon2id$v=19$m=65536,t=3,p=4$solo-una-parte", "cualquier-cosa")
	if err == nil {
		t.Fatal("se esperaba un error con un hash con formato incompleto")
	}
}

func TestVerifyPassword_DifferentValidParamsStillVerify(t *testing.T) {
	salt := []byte("0123456789abcdef")
	hash := buildHash(argon2.Version, 128*1024, 2, 2, salt, 32, "clave-de-prueba")

	ok, err := VerifyPassword(hash, "clave-de-prueba")
	if err != nil {
		t.Fatalf("VerifyPassword falló con parámetros válidos distintos de los actuales: %v", err)
	}
	if !ok {
		t.Fatal("se esperaba que verificara OK con parámetros válidos aunque distintos de las constantes actuales")
	}
}

func TestVerifyPassword_RejectsUnsupportedVersion(t *testing.T) {
	salt := []byte("0123456789abcdef")
	hash := buildHashRaw(16, argon2Memory, argon2Time, argon2Threads, salt, dummyHashBytes)

	_, err := VerifyPassword(hash, "clave-de-prueba")
	if err == nil {
		t.Fatal("se esperaba un error con una versión de Argon2 no soportada")
	}
}

func TestVerifyPassword_RejectsOutOfRangeMemory(t *testing.T) {
	salt := []byte("0123456789abcdef")

	cases := []struct {
		name   string
		memory uint32
	}{
		{"por debajo del mínimo", minArgon2Memory - 1},
		{"muy por encima del máximo (simula manipulación)", 4_000_000}, // ~4 GiB en KiB
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hash := buildHashRaw(argon2.Version, c.memory, argon2Time, argon2Threads, salt, dummyHashBytes)
			_, err := VerifyPassword(hash, "clave-de-prueba")
			if err == nil {
				t.Fatalf("se esperaba un error con memory=%d fuera de rango", c.memory)
			}
		})
	}
}

func TestVerifyPassword_RejectsOutOfRangeTime(t *testing.T) {
	salt := []byte("0123456789abcdef")

	cases := []struct {
		name string
		time uint32
	}{
		{"por debajo del mínimo", minArgon2Time - 1},
		{"por encima del máximo", maxArgon2Time + 1},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hash := buildHashRaw(argon2.Version, argon2Memory, c.time, argon2Threads, salt, dummyHashBytes)
			_, err := VerifyPassword(hash, "clave-de-prueba")
			if err == nil {
				t.Fatalf("se esperaba un error con time=%d fuera de rango", c.time)
			}
		})
	}
}

func TestVerifyPassword_RejectsOutOfRangeThreads(t *testing.T) {
	salt := []byte("0123456789abcdef")

	cases := []struct {
		name    string
		threads uint8
	}{
		{"por debajo del mínimo", minArgon2Threads - 1},
		{"por encima del máximo", maxArgon2Threads + 1},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hash := buildHashRaw(argon2.Version, argon2Memory, argon2Time, c.threads, salt, dummyHashBytes)
			_, err := VerifyPassword(hash, "clave-de-prueba")
			if err == nil {
				t.Fatalf("se esperaba un error con threads=%d fuera de rango", c.threads)
			}
		})
	}
}

func TestVerifyPassword_RejectsOutOfRangeSaltLength(t *testing.T) {
	tooShortSalt := []byte("corta") // 5 bytes, por debajo de minSaltLen
	hash := buildHashRaw(argon2.Version, argon2Memory, argon2Time, argon2Threads, tooShortSalt, dummyHashBytes)

	_, err := VerifyPassword(hash, "clave-de-prueba")
	if err == nil {
		t.Fatal("se esperaba un error con un salt más corto que el mínimo permitido")
	}
}

func TestVerifyPassword_RejectsOutOfRangeHashLength(t *testing.T) {
	salt := []byte("0123456789abcdef")
	tooShortHash := make([]byte, 4) // por debajo de minHashLen
	hash := buildHashRaw(argon2.Version, argon2Memory, argon2Time, argon2Threads, salt, tooShortHash)

	_, err := VerifyPassword(hash, "clave-de-prueba")
	if err == nil {
		t.Fatal("se esperaba un error con un hash más corto que el mínimo permitido")
	}
}
