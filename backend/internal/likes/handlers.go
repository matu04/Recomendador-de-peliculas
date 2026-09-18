package likes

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

// maxRequestBodyBytes acota el tamaño del body de PUT /likes/{id}, igual
// que en auth: el payload real es chico, esto solo evita que un cliente
// fuerce al servidor a leer un body arbitrariamente grande.
const maxRequestBodyBytes = 4 << 10 // 4 KiB

type likesService interface {
	Like(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Like, error)
	Unlike(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error
	List(ctx context.Context, userID uuid.UUID) ([]Like, error)
}

type likeRequest struct {
	Title      string  `json:"title"`
	PosterPath *string `json:"poster_path"`
}

type likeResponse struct {
	TMDBMovieID int     `json:"tmdb_movie_id"`
	Title       string  `json:"title"`
	PosterPath  *string `json:"poster_path"`
	CreatedAt   string  `json:"created_at"`
}

type likesListResponse struct {
	Likes []likeResponse `json:"likes"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func LikeHandler(svc likesService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		tmdbMovieID, ok := parseTMDBMovieID(w, r)
		if !ok {
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		var req likeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "cuerpo de la petición inválido"})
			return
		}

		like, err := svc.Like(r.Context(), userID, tmdbMovieID, req.Title, req.PosterPath)
		if err != nil {
			writeServiceError(w, err)
			return
		}

		writeJSON(w, http.StatusOK, toLikeResponse(like))
	}
}

func UnlikeHandler(svc likesService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		tmdbMovieID, ok := parseTMDBMovieID(w, r)
		if !ok {
			return
		}

		if err := svc.Unlike(r.Context(), userID, tmdbMovieID); err != nil {
			writeServiceError(w, err)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	}
}

func ListLikesHandler(svc likesService) http.HandlerFunc {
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

		resp := likesListResponse{Likes: make([]likeResponse, 0, len(result))}
		for _, l := range result {
			resp.Likes = append(resp.Likes, toLikeResponse(l))
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

func parseTMDBMovieID(w http.ResponseWriter, r *http.Request) (id int, ok bool) {
	raw := r.PathValue("tmdb_movie_id")
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "tmdb_movie_id inválido"})
		return 0, false
	}
	return id, true
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidTMDBMovieID), errors.Is(err, ErrInvalidTitle):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
	default:
		log.Printf("error inesperado en likes: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
	}
}

func toLikeResponse(l Like) likeResponse {
	return likeResponse{
		TMDBMovieID: l.TMDBMovieID,
		Title:       l.Title,
		PosterPath:  l.PosterPath,
		CreatedAt:   l.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
