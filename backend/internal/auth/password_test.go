package auth

import "testing"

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
