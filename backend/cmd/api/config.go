package main

import (
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
)

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func port() string {
	return getEnv("API_PORT", "8080")
}

// avatarDir es el directorio (un volumen de Docker) donde se guardan las fotos de
// perfil.
func avatarDir() string {
	return getEnv("AVATAR_DIR", "/data/avatars")
}

func postgresDSN() string {
	u := url.URL{
		Scheme: "postgres",
		User: url.UserPassword(
			getEnv("POSTGRES_USER", "postgres"),
			getEnv("POSTGRES_PASSWORD", ""),
		),
		Host:     getEnv("POSTGRES_HOST", "localhost") + ":" + getEnv("POSTGRES_PORT", "5432"),
		Path:     "/" + getEnv("POSTGRES_DB", "postgres"),
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

func redisAddr() string {
	return getEnv("REDIS_HOST", "localhost") + ":" + getEnv("REDIS_PORT", "6379")
}

func redisDB() int {
	db, err := strconv.Atoi(getEnv("REDIS_DB", "0"))
	if err != nil {
		return 0
	}
	return db
}

func jwtSecret() string {
	return getEnv("JWT_SECRET", "")
}

func jwtExpirationMinutes() int {
	minutes, err := strconv.Atoi(getEnv("JWT_EXPIRATION_MINUTES", "60"))
	if err != nil || minutes <= 0 {
		return 60
	}
	return minutes
}

func tmdbAccessToken() string {
	return getEnv("TMDB_ACCESS_TOKEN", "")
}

// customBaseURL devuelve la URL base opcional de un proveedor externo, o "" si no
// está definida (uso normal: se usa la oficial). Solo sirve para pruebas con
// proveedores falsos; una URL inválida hace fallar el arranque.
func customBaseURL(key string) string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		log.Fatalf("%s debe ser una URL http(s) válida", key)
	}
	log.Printf("ATENCIÓN: %s personalizada (solo para pruebas con proveedores falsos)", key)
	return raw
}
