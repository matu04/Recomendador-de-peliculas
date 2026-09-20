package movies

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
)

type moviesService interface {
	Popular(ctx context.Context, page int, language string) (PagedResult, error)
	Search(ctx context.Context, query string, page int, language string) (PagedResult, error)
	Genres(ctx context.Context, language string) ([]Genre, error)
	Detail(ctx context.Context, id int, language string) (MovieDetail, error)
	Poster(ctx context.Context, id int) (string, error)
}

type errorResponse struct {
	Error string `json:"error"`
}

func PopularHandler(svc moviesService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, ok := parsePage(w, r)
		if !ok {
			return
		}

		result, err := svc.Popular(r.Context(), page, r.URL.Query().Get("language"))
		writeMoviesResult(w, result, err)
	}
}

func SearchHandler(svc moviesService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query().Get("q")
		if query == "" {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "parámetro q requerido"})
			return
		}

		page, ok := parsePage(w, r)
		if !ok {
			return
		}

		result, err := svc.Search(r.Context(), query, page, r.URL.Query().Get("language"))
		writeMoviesResult(w, result, err)
	}
}

// parsePage lee y valida el parámetro page. Si es inválido escribe la
// respuesta 400 y devuelve ok=false para que el handler corte ahí.
func parsePage(w http.ResponseWriter, r *http.Request) (page int, ok bool) {
	raw := r.URL.Query().Get("page")
	if raw == "" {
		return 1, true
	}

	page, err := strconv.Atoi(raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "parámetro page inválido"})
		return 0, false
	}
	if page < minPage || page > maxPage {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "parámetro page inválido"})
		return 0, false
	}
	return page, true
}

type genresResponse struct {
	Genres []Genre `json:"genres"`
}

// GenresHandler devuelve los géneros de películas. ?language=es|en (por defecto es).
func GenresHandler(svc moviesService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		genres, err := svc.Genres(r.Context(), r.URL.Query().Get("language"))
		if err != nil {
			switch {
			case errors.Is(err, ErrInvalidLanguage):
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: "parámetro language inválido"})
			case errors.Is(err, ErrUpstream):
				log.Printf("error consultando TMDB: %v", err)
				writeJSON(w, http.StatusBadGateway, errorResponse{Error: "error consultando el catálogo de películas"})
			default:
				log.Printf("error inesperado en movies: %v", err)
				writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			}
			return
		}
		if genres == nil {
			genres = []Genre{}
		}
		writeJSON(w, http.StatusOK, genresResponse{Genres: genres})
	}
}

// DetailHandler devuelve la ficha de una película. ?language=es|en (por defecto es).
func DetailHandler(svc moviesService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "id de película inválido"})
			return
		}

		detail, err := svc.Detail(r.Context(), id, r.URL.Query().Get("language"))
		if err != nil {
			switch {
			case errors.Is(err, ErrInvalidMovieID):
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: "id de película inválido"})
			case errors.Is(err, ErrInvalidLanguage):
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: "parámetro language inválido"})
			case errors.Is(err, ErrMovieNotFound):
				writeJSON(w, http.StatusNotFound, errorResponse{Error: "película no encontrada"})
			case errors.Is(err, ErrUpstream):
				log.Printf("error consultando TMDB: %v", err)
				writeJSON(w, http.StatusBadGateway, errorResponse{Error: "error consultando el catálogo de películas"})
			default:
				log.Printf("error inesperado en movies: %v", err)
				writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			}
			return
		}
		writeJSON(w, http.StatusOK, detail)
	}
}

type posterResponse struct {
	PosterPath string `json:"poster_path"`
}

// PosterHandler devuelve el póster que debe mostrarse para una película (en
// inglés, con alternativas). No depende del idioma. poster_path es "" si la
// película no tiene ninguno.
func PosterHandler(svc moviesService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "id de película inválido"})
			return
		}

		path, err := svc.Poster(r.Context(), id)
		if err != nil {
			switch {
			case errors.Is(err, ErrInvalidMovieID):
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: "id de película inválido"})
			case errors.Is(err, ErrMovieNotFound):
				writeJSON(w, http.StatusNotFound, errorResponse{Error: "película no encontrada"})
			case errors.Is(err, ErrUpstream):
				log.Printf("error consultando TMDB: %v", err)
				writeJSON(w, http.StatusBadGateway, errorResponse{Error: "error consultando el catálogo de películas"})
			default:
				log.Printf("error inesperado en movies: %v", err)
				writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			}
			return
		}
		writeJSON(w, http.StatusOK, posterResponse{PosterPath: path})
	}
}

func writeMoviesResult(w http.ResponseWriter, result PagedResult, err error) {
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidPage), errors.Is(err, ErrEmptyQuery), errors.Is(err, ErrInvalidLanguage):
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "parámetros inválidos"})
		case errors.Is(err, ErrUpstream):
			log.Printf("error consultando TMDB: %v", err)
			writeJSON(w, http.StatusBadGateway, errorResponse{Error: "error consultando el catálogo de películas"})
		default:
			log.Printf("error inesperado en movies: %v", err)
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
		}
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
