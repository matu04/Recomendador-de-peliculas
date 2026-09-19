package main

import (
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"

	"backend/internal/recommendations"
)

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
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

const (
	defaultGroqModel         = "openai/gpt-oss-20b"
	defaultGroqRatePerMinute = 10
)

// Los secretos se leen con TrimSpace: un salto de línea o espacio de más al
// copiar la variable rompería el header Authorization (y se reintentaría como
// si fuera un error de red).

func tmdbAccessToken() string {
	return strings.TrimSpace(os.Getenv("TMDB_ACCESS_TOKEN"))
}

func groqAPIKey() string {
	return strings.TrimSpace(os.Getenv("GROQ_API_KEY"))
}

func groqModel() string {
	return strings.TrimSpace(getEnv("GROQ_MODEL", defaultGroqModel))
}

// groqRatePerMinute es el límite NUESTRO de llamadas a Groq por minuto (token
// bucket local), no el límite real de la cuenta. Un valor inválido o no
// positivo cae al default conservador.
func groqRatePerMinute() int {
	return positiveIntEnv("GROQ_RATE_PER_MINUTE", defaultGroqRatePerMinute)
}

func maxAttempts() int {
	return positiveIntEnv("RECOMMENDATION_MAX_ATTEMPTS", recommendations.DefaultMaxAttempts)
}

// positiveIntEnv lee un entero positivo. Si la variable no está definida usa el
// default en silencio; si está definida pero no es un entero positivo, usa el
// default y ADVIERTE en el log (un typo en, por ejemplo, GROQ_RATE_PER_MINUTE
// no debe pasar inadvertido). La advertencia nombra la variable y el default
// pero nunca imprime el valor recibido, por si alguien pegó ahí un secreto.
func positiveIntEnv(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		log.Printf("advertencia: %s no es un entero positivo; se usa el valor por defecto %d", key, fallback)
		return fallback
	}
	return n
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
