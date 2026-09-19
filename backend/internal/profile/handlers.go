package profile

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/google/uuid"

	"backend/internal/auth"
	"backend/internal/users"
)

// maxPreferencesBodyBytes acota el body de PUT /me/preferences (500 caracteres
// de descripción más dos listas cortas caben con holgura).
const maxPreferencesBodyBytes = 8 << 10

type userService interface {
	Me(ctx context.Context, userID uuid.UUID) (Me, error)
	GetPreferences(ctx context.Context, userID uuid.UUID) (Preferences, bool, error)
	SavePreferences(ctx context.Context, userID uuid.UUID, prefs Preferences) (Preferences, error)
}

type meResponse struct {
	ID                       string `json:"id"`
	Username                 string `json:"username"`
	FavoritesCount           int    `json:"favorites_count"`
	MinFavorites             int    `json:"min_favorites"`
	HasPreferences           bool   `json:"has_preferences"`
	CanRequestRecommendation bool   `json:"can_request_recommendation"`
	OnboardingCompleted      bool   `json:"onboarding_completed"`
}

type preferencesRequest struct {
	FavoriteGenreIDs []int  `json:"favorite_genre_ids"`
	AvoidedGenreIDs  []int  `json:"avoided_genre_ids"`
	TasteDescription string `json:"taste_description"`
}

type preferencesResponse struct {
	FavoriteGenreIDs []int  `json:"favorite_genre_ids"`
	AvoidedGenreIDs  []int  `json:"avoided_genre_ids"`
	TasteDescription string `json:"taste_description"`
	Configured       bool   `json:"configured"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// MeHandler devuelve el estado del usuario autenticado. El id sale siempre del
// token: no existe forma de consultar a otro usuario.
func MeHandler(svc userService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		me, err := svc.Me(r.Context(), userID)
		if err != nil {
			writeServiceError(w, err)
			return
		}

		writeJSON(w, http.StatusOK, meResponse{
			ID:                       me.ID.String(),
			Username:                 me.Username,
			FavoritesCount:           me.FavoritesCount,
			MinFavorites:             me.MinFavorites,
			HasPreferences:           me.HasPreferences,
			CanRequestRecommendation: me.CanRequestRecommendation,
			OnboardingCompleted:      me.OnboardingCompleted,
		})
	}
}

func GetPreferencesHandler(svc userService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		prefs, configured, err := svc.GetPreferences(r.Context(), userID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toPreferencesResponse(prefs, configured))
	}
}

// PutPreferencesHandler reemplaza por completo las preferencias del usuario
// autenticado. Los campos ausentes equivalen a vacío.
func PutPreferencesHandler(svc userService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxPreferencesBodyBytes)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var req preferencesRequest
		if err := decoder.Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "cuerpo de la petición inválido"})
			return
		}

		saved, err := svc.SavePreferences(r.Context(), userID, Preferences{
			FavoriteGenreIDs: req.FavoriteGenreIDs,
			AvoidedGenreIDs:  req.AvoidedGenreIDs,
			TasteDescription: req.TasteDescription,
		})
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toPreferencesResponse(saved, true))
	}
}

func toPreferencesResponse(prefs Preferences, configured bool) preferencesResponse {
	return preferencesResponse{
		FavoriteGenreIDs: nonNil(prefs.FavoriteGenreIDs),
		AvoidedGenreIDs:  nonNil(prefs.AvoidedGenreIDs),
		TasteDescription: prefs.TasteDescription,
		Configured:       configured,
	}
}

// nonNil evita que un slice vacío se serialice como null.
func nonNil(ids []int) []int {
	if ids == nil {
		return []int{}
	}
	return ids
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidPreferences):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
	case errors.Is(err, users.ErrNotFound):
		// El token es válido pero el usuario ya no existe.
		writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
	default:
		log.Printf("error inesperado en users: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
