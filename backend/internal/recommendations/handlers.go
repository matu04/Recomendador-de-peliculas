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
	GetRequest(ctx context.Context, userID, requestID uuid.UUID) (RequestView, error)
	ListRequests(ctx context.Context, userID uuid.UUID) ([]RequestView, error)
}

type createResponse struct {
	RequestID string `json:"request_id"`
	Status    string `json:"status"`
}

// requestResponse es el JSON de una solicitud. Lo usan tanto el GET
// individual como cada ítem del historial, así el frontend necesita un único
// modelo. recommendation SIEMPRE está presente: null salvo en COMPLETED.
type requestResponse struct {
	RequestID      string                  `json:"request_id"`
	Status         string                  `json:"status"`
	Attempts       int                     `json:"attempts"`
	LastError      *string                 `json:"last_error"`
	CreatedAt      string                  `json:"created_at"`
	UpdatedAt      string                  `json:"updated_at"`
	Recommendation *recommendationResponse `json:"recommendation"`
}

// recommendationResponse es el snapshot mínimo de la película recomendada.
// poster_path es relativo (como lo entrega TMDB) y puede ser null.
type recommendationResponse struct {
	TMDBMovieID int     `json:"tmdb_movie_id"`
	Title       string  `json:"title"`
	PosterPath  *string `json:"poster_path"`
	Reasoning   string  `json:"reasoning"`
}

// listResponse es el historial: siempre {"requests":[...]}, con un slice vacío
// (nunca null) si el usuario no tiene solicitudes.
type listResponse struct {
	Requests []requestResponse `json:"requests"`
}

func toRequestResponse(view RequestView) requestResponse {
	resp := requestResponse{
		RequestID: view.ID.String(),
		Status:    string(view.Status),
		Attempts:  view.Attempts,
		LastError: view.LastError,
		CreatedAt: view.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: view.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if view.Recommendation != nil {
		resp.Recommendation = &recommendationResponse{
			TMDBMovieID: view.Recommendation.TMDBMovieID,
			Title:       view.Recommendation.Title,
			PosterPath:  view.Recommendation.PosterPath,
			Reasoning:   view.Recommendation.Reasoning,
		}
	}
	return resp
}

type errorResponse struct {
	Error     string `json:"error"`
	RequestID string `json:"request_id,omitempty"`
}

// notEnoughFavoritesResponse lleva un code estable para que la interfaz pueda
// traducir el mensaje sin depender del texto del servidor.
type notEnoughFavoritesResponse struct {
	Error    string `json:"error"`
	Code     string `json:"code"`
	Required int    `json:"required"`
	Current  int    `json:"current"`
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
			var notEnough *NotEnoughFavoritesError
			if errors.As(err, &notEnough) {
				writeJSON(w, http.StatusUnprocessableEntity, notEnoughFavoritesResponse{
					Error:    notEnough.Error(),
					Code:     "not_enough_favorites",
					Required: notEnough.Required,
					Current:  notEnough.Current,
				})
				return
			}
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

// GetRequestHandler devuelve el estado de una solicitud y, si está COMPLETED,
// su recomendación. Una solicitud inexistente o de otro usuario da 404 (no se
// distingue). Una solicitud COMPLETED sin recomendación es una violación de la
// invariante del dominio: 500 genérico, sin exponer el detalle.
func GetRequestHandler(svc recommendationsService) http.HandlerFunc {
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

		view, err := svc.GetRequest(r.Context(), userID, requestID)
		if err != nil {
			switch {
			case errors.Is(err, ErrNotFound):
				writeJSON(w, http.StatusNotFound, errorResponse{Error: "solicitud no encontrada"})
			case errors.Is(err, ErrInconsistentState):
				// El servicio ya logueó la inconsistencia.
				writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			default:
				log.Printf("error inesperado consultando recommendation request: %v", err)
				writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			}
			return
		}

		writeJSON(w, http.StatusOK, toRequestResponse(view))
	}
}

// ListRequestsHandler devuelve el historial del usuario autenticado, de la más
// reciente a la más antigua (hasta historyLimit). El user_id sale siempre del
// token.
func ListRequestsHandler(svc recommendationsService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		views, err := svc.ListRequests(r.Context(), userID)
		if err != nil {
			log.Printf("error inesperado listando recommendation requests: %v", err)
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			return
		}

		resp := listResponse{Requests: make([]requestResponse, 0, len(views))}
		for _, view := range views {
			resp.Requests = append(resp.Requests, toRequestResponse(view))
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
