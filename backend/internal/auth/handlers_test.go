package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegisterHandler_Success(t *testing.T) {
	svc := newTestService(newFakeUserRepository())
	handler := RegisterHandler(svc)

	body := bytes.NewBufferString(`{"username":"mateo","password":"clave-segura-123"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", body)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status esperado %d, recibido %d: %s", http.StatusCreated, rec.Code, rec.Body.String())
	}

	var resp registerResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if resp.Username != "mateo" || resp.ID == "" {
		t.Fatalf("respuesta inesperada: %+v", resp)
	}
}

func TestRegisterHandler_DuplicateUsername(t *testing.T) {
	svc := newTestService(newFakeUserRepository())
	handler := RegisterHandler(svc)

	makeReq := func() *httptest.ResponseRecorder {
		body := bytes.NewBufferString(`{"username":"mateo","password":"clave-segura-123"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", body)
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}

	first := makeReq()
	if first.Code != http.StatusCreated {
		t.Fatalf("primer registro debería ser 201, fue %d", first.Code)
	}

	second := makeReq()
	if second.Code != http.StatusConflict {
		t.Fatalf("status esperado %d, recibido %d", http.StatusConflict, second.Code)
	}
}

func TestRegisterHandler_InvalidInput(t *testing.T) {
	svc := newTestService(newFakeUserRepository())
	handler := RegisterHandler(svc)

	body := bytes.NewBufferString(`{"username":"ab","password":"corta"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", body)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestRegisterHandler_MalformedJSON(t *testing.T) {
	svc := newTestService(newFakeUserRepository())
	handler := RegisterHandler(svc)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader("no es json"))
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLoginHandler_Success(t *testing.T) {
	repo := newFakeUserRepository()
	svc := newTestService(repo)

	registerBody := bytes.NewBufferString(`{"username":"mateo","password":"clave-segura-123"}`)
	registerReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", registerBody)
	registerRec := httptest.NewRecorder()
	RegisterHandler(svc)(registerRec, registerReq)
	if registerRec.Code != http.StatusCreated {
		t.Fatalf("registro previo falló: %d", registerRec.Code)
	}

	loginBody := bytes.NewBufferString(`{"username":"mateo","password":"clave-segura-123"}`)
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", loginBody)
	loginRec := httptest.NewRecorder()
	LoginHandler(svc)(loginRec, loginReq)

	if loginRec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d: %s", http.StatusOK, loginRec.Code, loginRec.Body.String())
	}

	var resp loginResponse
	if err := json.Unmarshal(loginRec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if resp.Token == "" {
		t.Fatal("se esperaba un token no vacío")
	}
}

func TestRegisterHandler_BodyTooLarge(t *testing.T) {
	svc := newTestService(newFakeUserRepository())
	handler := RegisterHandler(svc)

	oversizedPassword := strings.Repeat("a", maxRequestBodyBytes+1)
	body := bytes.NewBufferString(`{"username":"mateo","password":"` + oversizedPassword + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", body)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestLoginHandler_WrongCredentials(t *testing.T) {
	svc := newTestService(newFakeUserRepository())

	body := bytes.NewBufferString(`{"username":"no-existe","password":"cualquier-clave"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", body)
	rec := httptest.NewRecorder()

	LoginHandler(svc)(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}
