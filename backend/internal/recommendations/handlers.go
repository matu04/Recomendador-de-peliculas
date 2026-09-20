package recommendations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"

	"backend/internal/auth"
)

type recommendationsService interface {
	CreateRequest(ctx context.Context, userID uuid.UUID, params RequestParams) (Request, error)
	GetRequest(ctx context.Context, userID, requestID uuid.UUID) (RequestView, error)
	ListRequests(ctx context.Context, userID uuid.UUID) ([]RequestView, error)
	Localize(ctx context.Context, views []RequestView, language string)
	SetFeedback(ctx context.Context, userID, requestID uuid.UUID, interested bool) error
	ClearFeedback(ctx context.Context, userID, requestID uuid.UUID) error
}

// maxCreateBodyBytes acota el body de POST /recommendations (la nota admite 300
// caracteres; el resto son valores cortos).
const maxCreateBodyBytes = 4 << 10

// createRequest es el body opcional de POST /recommendations.
type createRequest struct {
	Mood     string `json:"mood"`
	Duration string `json:"duration"`
	Note     string `json:"note"`
	Locale   string `json:"locale"`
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
	// Feedback: true "me interesa", false "no me interesa", null sin opinión.
	Feedback *bool `json:"feedback"`
	// Params son los criterios con que se pidió (para poder repetirlos).
	Params paramsResponse `json:"params"`
}

// paramsResponse son los criterios de la solicitud; "" = sin preferencia.
type paramsResponse struct {
	Mood     string `json:"mood"`
	Duration string `json:"duration"`
	Note     string `json:"note"`
	Locale   string `json:"locale"`
}

// recommendationResponse es el snapshot mínimo de la película recomendada.
// poster_path es relativo (como lo entrega TMDB) y puede ser null.
type recommendationResponse struct {
	TMDBMovieID int     `json:"tmdb_movie_id"`
	Title       string  `json:"title"`
	PosterPath  *string `json:"poster_path"`
	// Reasoning está en reasoning_language. Si se pidió otro idioma (?language=) y
	// su traducción aún no está lista, viene vacío y translation_status es
	// PENDING (o FAILED si no se pudo traducir); "" en translation_status = lista.
	Reasoning         string `json:"reasoning"`
	ReasoningLanguage string `json:"reasoning_language"`
	TranslationStatus string `json:"translation_status"`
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
		Feedback:  view.Feedback,
		Params: paramsResponse{
			Mood:     view.Params.Mood,
			Duration: view.Params.Duration,
			Note:     view.Params.Note,
			Locale:   view.Params.Locale,
		},
	}
	if view.Recommendation != nil {
		resp.Recommendation = &recommendationResponse{
			TMDBMovieID: view.Recommendation.TMDBMovieID,
			Title:       view.Recommendation.Title,
			PosterPath:  view.Recommendation.PosterPath,
			Reasoning:   view.Recommendation.Reasoning,

			ReasoningLanguage: view.Recommendation.Language,
			TranslationStatus: translationStatusName(view.Recommendation.TranslationStatus),
		}
	}
	return resp
}

// translationStatusName: "READY" cuando la explicación ya está en el idioma pedido.
func translationStatusName(status TranslationStatus) string {
	if status == "" {
		return "READY"
	}
	return string(status)
}

// readLanguage lee el parámetro opcional ?language=es|en. Vacío = idioma original
// de la recomendación. Si es inválido escribe 400 y devuelve ok=false.
func readLanguage(w http.ResponseWriter, r *http.Request) (string, bool) {
	language := r.URL.Query().Get("language")
	if language != "" && !validLocales[language] {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "parámetro language inválido"})
		return "", false
	}
	return language, true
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

		params, ok := readCreateParams(w, r)
		if !ok {
			return
		}

		req, err := svc.CreateRequest(r.Context(), userID, params)
		if err != nil {
			if errors.Is(err, ErrInvalidParams) {
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
				return
			}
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

// readCreateParams lee el body opcional: sin body equivale a "sin preferencias".
// Un body inválido, con campos desconocidos o demasiado grande es 400.
func readCreateParams(w http.ResponseWriter, r *http.Request) (RequestParams, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCreateBodyBytes))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "cuerpo de la petición inválido"})
		return RequestParams{}, false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return RequestParams{}, true
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var req createRequest
	if err := decoder.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "cuerpo de la petición inválido"})
		return RequestParams{}, false
	}
	return RequestParams{Mood: req.Mood, Duration: req.Duration, Note: req.Note, Locale: req.Locale}, true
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

		language, ok := readLanguage(w, r)
		if !ok {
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

		views := []RequestView{view}
		svc.Localize(r.Context(), views, language)
		writeJSON(w, http.StatusOK, toRequestResponse(views[0]))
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

		language, ok := readLanguage(w, r)
		if !ok {
			return
		}

		views, err := svc.ListRequests(r.Context(), userID)
		if err != nil {
			log.Printf("error inesperado listando recommendation requests: %v", err)
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			return
		}

		svc.Localize(r.Context(), views, language)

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

// maxFeedbackBodyBytes acota el body de PUT .../feedback ({"interested": bool}).
const maxFeedbackBodyBytes = 1 << 10

// feedbackRequest usa puntero para distinguir "campo ausente" de false.
type feedbackRequest struct {
	Interested *bool `json:"interested"`
}

// SetFeedbackHandler atiende PUT /recommendations/{request_id}/feedback.
func SetFeedbackHandler(svc recommendationsService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, requestID, ok := feedbackTarget(w, r)
		if !ok {
			return
		}

		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxFeedbackBodyBytes))
		decoder.DisallowUnknownFields()
		var req feedbackRequest
		if err := decoder.Decode(&req); err != nil || req.Interested == nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "se requiere interested (true o false)"})
			return
		}

		if err := svc.SetFeedback(r.Context(), userID, requestID, *req.Interested); err != nil {
			writeFeedbackError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, feedbackResponse{RequestID: requestID.String(), Feedback: req.Interested})
	}
}

// ClearFeedbackHandler atiende DELETE /recommendations/{request_id}/feedback.
func ClearFeedbackHandler(svc recommendationsService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, requestID, ok := feedbackTarget(w, r)
		if !ok {
			return
		}
		if err := svc.ClearFeedback(r.Context(), userID, requestID); err != nil {
			writeFeedbackError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type feedbackResponse struct {
	RequestID string `json:"request_id"`
	Feedback  *bool  `json:"feedback"`
}

func feedbackTarget(w http.ResponseWriter, r *http.Request) (userID, requestID uuid.UUID, ok bool) {
	userID, ok = auth.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
		return uuid.Nil, uuid.Nil, false
	}
	requestID, err := uuid.Parse(r.PathValue("request_id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "request_id inválido"})
		return uuid.Nil, uuid.Nil, false
	}
	return userID, requestID, true
}

func writeFeedbackError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "solicitud no encontrada"})
	case errors.Is(err, ErrNotCompleted):
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
	default:
		log.Printf("error inesperado guardando feedback: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
	}
}
