package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func okPing(context.Context) error { return nil }

func TestHealthHandler_AllHealthy(t *testing.T) {
	handler := newHealthHandler(okPing, okPing)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d", http.StatusOK, rec.Code)
	}

	var body healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if body.Status != "ok" || body.Postgres != "ok" || body.Redis != "ok" {
		t.Fatalf("body inesperado: %+v", body)
	}
}

func TestHealthHandler_PostgresDown(t *testing.T) {
	failingPing := func(context.Context) error { return errors.New("connection refused") }
	handler := newHealthHandler(failingPing, okPing)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status esperado %d, recibido %d", http.StatusServiceUnavailable, rec.Code)
	}

	var body healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if body.Status != "degraded" || body.Redis != "ok" {
		t.Fatalf("body inesperado: %+v", body)
	}
	if body.Postgres == "ok" {
		t.Fatalf("se esperaba que postgres reportara error, body: %+v", body)
	}
}

func TestHealthHandler_RedisDown(t *testing.T) {
	failingPing := func(context.Context) error { return errors.New("connection refused") }
	handler := newHealthHandler(okPing, failingPing)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status esperado %d, recibido %d", http.StatusServiceUnavailable, rec.Code)
	}

	var body healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if body.Status != "degraded" || body.Postgres != "ok" {
		t.Fatalf("body inesperado: %+v", body)
	}
	if body.Redis == "ok" {
		t.Fatalf("se esperaba que redis reportara error, body: %+v", body)
	}
}

func TestPortDefault(t *testing.T) {
	t.Setenv("API_PORT", "")
	if got := port(); got != "8080" {
		t.Fatalf("puerto default esperado 8080, recibido %q", got)
	}
}

func TestPortFromEnv(t *testing.T) {
	t.Setenv("API_PORT", "9090")
	if got := port(); got != "9090" {
		t.Fatalf("puerto esperado 9090, recibido %q", got)
	}
}

func TestRedisDBDefault(t *testing.T) {
	t.Setenv("REDIS_DB", "")
	if got := redisDB(); got != 0 {
		t.Fatalf("REDIS_DB default esperado 0, recibido %d", got)
	}
}

func TestRedisDBFromEnv(t *testing.T) {
	t.Setenv("REDIS_DB", "3")
	if got := redisDB(); got != 3 {
		t.Fatalf("REDIS_DB esperado 3, recibido %d", got)
	}
}
