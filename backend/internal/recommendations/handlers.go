package recommendations

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"

	"backend/internal/auth"
)

type recommendationsService interface {
	CreateRequest(ctx context.Context, userID uuid.UUID) (Request, error)
	GetStatus(ctx context.Context, userID, requestID uuid.UUID) (Request, error)
}

type createResponse struct {
	RequestID string `json:"request_id"`
	Status    string `json:"status"`
}

type statusResponse struct {
	RequestID string  `json:"request_id"`
	Status    string  `json:"status"`
	Attempts  int     `json:"attempts"`
	LastError *string `json:"last_error"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

type errorResponse struct {
	Error     string `json:"error"`
	RequestID string `json:"request_id,omitempty"`
}

func CreateRequestHandler(svc recommendationsService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		req, err := svc.CreateRequest(r.Context(), userID)
		if err != nil {
			if errors.Is(err, ErrEnqueueFailed) {
				writeJSON(w, http.StatusServiceUnavailable, errorResponse{
					Error:     "no se pudo encolar la solicitud",
					RequestID: req.ID.String(),
				})
				return
			}
			log.Printf("error inesperado creando recommendation request: %v", err)
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			return
		}

		writeJSON(w, http.StatusAccepted, createResponse{
			RequestID: req.ID.String(),
			Status:    string(req.Status),
		})
	}
}

func GetStatusHandler(svc recommendationsService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		requestID, err := uuid.Parse(r.PathValue("request_id"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "request_id inválido"})
			return
		}

		req, err := svc.GetStatus(r.Context(), userID, requestID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				writeJSON(w, http.StatusNotFound, errorResponse{Error: "solicitud no encontrada"})
				return
			}
			log.Printf("error inesperado consultando recommendation request: %v", err)
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			return
		}

		writeJSON(w, http.StatusOK, statusResponse{
			RequestID: req.ID.String(),
			Status:    string(req.Status),
			Attempts:  req.Attempts,
			LastError: req.LastError,
			CreatedAt: req.CreatedAt.UTC().Format(time.RFC3339),
			UpdatedAt: req.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
