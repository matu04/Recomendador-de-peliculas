package interests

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

// maxRequestBodyBytes acota el body de PUT /interests/{id}, igual que en likes.
const maxRequestBodyBytes = 4 << 10 // 4 KiB

type interestsService interface {
	Add(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Interest, error)
	Remove(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error
	List(ctx context.Context, userID uuid.UUID) ([]Interest, error)
}

type interestRequest struct {
	Title      string  `json:"title"`
	PosterPath *string `json:"poster_path"`
}

type interestResponse struct {
	TMDBMovieID int     `json:"tmdb_movie_id"`
	Title       string  `json:"title"`
	PosterPath  *string `json:"poster_path"`
	CreatedAt   string  `json:"created_at"`
}

type interestListResponse struct {
	Interests []interestResponse `json:"interests"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// AddHandler atiende PUT /interests/{tmdb_movie_id}. El user_id sale del token.
func AddHandler(svc interestsService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, movieID, ok := requestTarget(w, r)
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		var req interestRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "cuerpo de la petición inválido"})
			return
		}
		item, err := svc.Add(r.Context(), userID, movieID, req.Title, req.PosterPath)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toResponse(item))
	}
}

// RemoveHandler atiende DELETE /interests/{tmdb_movie_id} (idempotente).
func RemoveHandler(svc interestsService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, movieID, ok := requestTarget(w, r)
		if !ok {
			return
		}
		if err := svc.Remove(r.Context(), userID, movieID); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// ListHandler atiende GET /interests: siempre {"interests":[...]}.
func ListHandler(svc interestsService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}
		items, err := svc.List(r.Context(), userID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		resp := interestListResponse{Interests: make([]interestResponse, 0, len(items))}
		for _, item := range items {
			resp.Interests = append(resp.Interests, toResponse(item))
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

func requestTarget(w http.ResponseWriter, r *http.Request) (userID uuid.UUID, movieID int, ok bool) {
	userID, ok = auth.UserIDFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
		return uuid.Nil, 0, false
	}
	movieID, err := strconv.Atoi(r.PathValue("tmdb_movie_id"))
	if err != nil || movieID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "tmdb_movie_id inválido"})
		return uuid.Nil, 0, false
	}
	return userID, movieID, true
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidTMDBMovieID), errors.Is(err, ErrInvalidTitle):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
	default:
		log.Printf("error inesperado en interests: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
	}
}

func toResponse(i Interest) interestResponse {
	return interestResponse{
		TMDBMovieID: i.TMDBMovieID,
		Title:       i.Title,
		PosterPath:  i.PosterPath,
		CreatedAt:   i.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
