package watched

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"backend/internal/auth"
)

// maxRequestBodyBytes acota el body de PUT /watched/{id}, igual que en likes.
const maxRequestBodyBytes = 4 << 10 // 4 KiB

type watchedService interface {
	MarkWatched(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string, rating *int) (Watch, error)
	Unwatch(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error
	ClearRating(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error
	List(ctx context.Context, userID uuid.UUID) ([]Watch, error)
}

// watchRequest: rating ausente o null significa "no tocar la puntuación".
type watchRequest struct {
	Title      string  `json:"title"`
	PosterPath *string `json:"poster_path"`
	Rating     *int    `json:"rating"`
}

type watchResponse struct {
	TMDBMovieID int     `json:"tmdb_movie_id"`
	Title       string  `json:"title"`
	PosterPath  *string `json:"poster_path"`
	Rating      *int    `json:"rating"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

type watchListResponse struct {
	Watched []watchResponse `json:"watched"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// MarkWatchedHandler atiende PUT /watched/{tmdb_movie_id}: marca como vista y,
// si viene rating, puntúa. El user_id sale siempre del token.
func MarkWatchedHandler(svc watchedService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, tmdbMovieID, ok := requestTarget(w, r)
		if !ok {
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		var req watchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "cuerpo de la petición inválido"})
			return
		}

		watch, err := svc.MarkWatched(r.Context(), userID, tmdbMovieID, req.Title, req.PosterPath, req.Rating)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toWatchResponse(watch))
	}
}

// UnwatchHandler atiende DELETE /watched/{tmdb_movie_id}.
func UnwatchHandler(svc watchedService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, tmdbMovieID, ok := requestTarget(w, r)
		if !ok {
			return
		}
		if err := svc.Unwatch(r.Context(), userID, tmdbMovieID); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// ClearRatingHandler atiende DELETE /watched/{tmdb_movie_id}/rating.
func ClearRatingHandler(svc watchedService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, tmdbMovieID, ok := requestTarget(w, r)
		if !ok {
			return
		}
		if err := svc.ClearRating(r.Context(), userID, tmdbMovieID); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// ListHandler atiende GET /watched.
func ListHandler(svc watchedService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}
		result, err := svc.List(r.Context(), userID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		resp := watchListResponse{Watched: make([]watchResponse, 0, len(result))}
		for _, item := range result {
			resp.Watched = append(resp.Watched, toWatchResponse(item))
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

// requestTarget resuelve el usuario autenticado y el id de la ruta; si algo
// falla ya respondió y devuelve ok=false.
func requestTarget(w http.ResponseWriter, r *http.Request) (userID uuid.UUID, tmdbMovieID int, ok bool) {
	userID, ok = auth.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
		return uuid.Nil, 0, false
	}
	tmdbMovieID, err := strconv.Atoi(r.PathValue("tmdb_movie_id"))
	if err != nil || tmdbMovieID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "tmdb_movie_id inválido"})
		return uuid.Nil, 0, false
	}
	return userID, tmdbMovieID, true
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidTMDBMovieID), errors.Is(err, ErrInvalidTitle), errors.Is(err, ErrInvalidRating):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
	default:
		log.Printf("error inesperado en watched: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
	}
}

func toWatchResponse(item Watch) watchResponse {
	return watchResponse{
		TMDBMovieID: item.TMDBMovieID,
		Title:       item.Title,
		PosterPath:  item.PosterPath,
		Rating:      item.Rating,
		CreatedAt:   item.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   item.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
