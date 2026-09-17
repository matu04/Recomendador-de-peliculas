package main

import (
	"net/url"
	"os"
	"strconv"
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
