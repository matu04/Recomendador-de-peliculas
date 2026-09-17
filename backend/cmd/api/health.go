package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type healthResponse struct {
	Status   string `json:"status"`
	Postgres string `json:"postgres"`
	Redis    string `json:"redis"`
}

func newHealthHandler(pingPostgres, pingRedis func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		resp := healthResponse{Status: "ok", Postgres: "ok", Redis: "ok"}
		healthy := true

		if err := pingPostgres(ctx); err != nil {
			resp.Postgres = "error: " + err.Error()
			healthy = false
		}
		if err := pingRedis(ctx); err != nil {
			resp.Redis = "error: " + err.Error()
			healthy = false
		}
		if !healthy {
			resp.Status = "degraded"
		}

		w.Header().Set("Content-Type", "application/json")
		if healthy {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		json.NewEncoder(w).Encode(resp)
	}
}
