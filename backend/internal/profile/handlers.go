package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"backend/internal/auth"
	"backend/internal/users"
)

// maxPreferencesBodyBytes acota el body de PUT /me/preferences (500 caracteres
// de descripción más dos listas cortas caben con holgura).
const maxPreferencesBodyBytes = 8 << 10

type userService interface {
	Me(ctx context.Context, userID uuid.UUID) (Me, error)
	UpdateDisplayName(ctx context.Context, userID uuid.UUID, raw *string) (Identity, error)
	SetAvatar(ctx context.Context, userID uuid.UUID, data []byte) (Identity, error)
	RemoveAvatar(ctx context.Context, userID uuid.UUID) (Identity, error)
	GetAvatar(ctx context.Context, userID uuid.UUID) (Avatar, error)
	GetPreferences(ctx context.Context, userID uuid.UUID) (Preferences, bool, error)
	SavePreferences(ctx context.Context, userID uuid.UUID, prefs Preferences) (Preferences, error)
}

type meResponse struct {
	ID                       string `json:"id"`
	Username                 string `json:"username"`
	DisplayName              string `json:"display_name"`
	HasAvatar                bool   `json:"has_avatar"`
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
			DisplayName:              me.DisplayName,
			HasAvatar:                me.HasAvatar,
			FavoritesCount:           me.FavoritesCount,
			MinFavorites:             me.MinFavorites,
			HasPreferences:           me.HasPreferences,
			CanRequestRecommendation: me.CanRequestRecommendation,
			OnboardingCompleted:      me.OnboardingCompleted,
		})
	}
}

// maxProfileBodyBytes acota el body de PUT /me/profile.
const maxProfileBodyBytes = 1 << 10

// identityResponse es el resultado de editar el perfil. username es el de
// autenticación y no cambia; display_name es el nombre que se muestra.
type identityResponse struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	HasAvatar   bool   `json:"has_avatar"`
}

func toIdentityResponse(i Identity) identityResponse {
	return identityResponse{Username: i.Username, DisplayName: i.DisplayName, HasAvatar: i.HasAvatar}
}

// PutProfileHandler atiende PUT /me/profile con {"display_name": "..."}. El campo
// es obligatorio; null o "" quitan el nombre visible y se vuelve a mostrar el
// username. Solo edita al usuario del token.
func PutProfileHandler(svc userService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProfileBodyBytes))
		decoder.DisallowUnknownFields()
		var req struct {
			DisplayName json.RawMessage `json:"display_name"`
		}
		if err := decoder.Decode(&req); err != nil || len(req.DisplayName) == 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "se requiere display_name (texto o null)"})
			return
		}
		var name *string
		if err := json.Unmarshal(req.DisplayName, &name); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "display_name debe ser texto o null"})
			return
		}

		identity, err := svc.UpdateDisplayName(r.Context(), userID, name)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toIdentityResponse(identity))
	}
}

// PutAvatarHandler atiende PUT /me/avatar. El body son los bytes de la imagen (no
// multipart). El tipo se determina por el contenido: el Content-Type y cualquier
// nombre de archivo del cliente se ignoran.
func PutAvatarHandler(svc userService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxAvatarBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeServiceError(w, ErrAvatarTooLarge)
				return
			}
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "cuerpo de la petición inválido"})
			return
		}

		identity, err := svc.SetAvatar(r.Context(), userID, data)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toIdentityResponse(identity))
	}
}

// DeleteAvatarHandler atiende DELETE /me/avatar (idempotente).
func DeleteAvatarHandler(svc userService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}
		if _, err := svc.RemoveAvatar(r.Context(), userID); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// GetAvatarHandler atiende GET /me/avatar: sirve SOLO la foto del usuario del
// token (no existe ninguna ruta para ver la de otro). La respuesta es privada,
// revalidable con ETag y no se deja que el navegador reinterprete el tipo.
func GetAvatarHandler(svc userService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "no autenticado"})
			return
		}

		avatar, err := svc.GetAvatar(r.Context(), userID)
		if err != nil {
			writeServiceError(w, err)
			return
		}

		etag := fmt.Sprintf(`"%d"`, avatar.UpdatedAt.UnixNano())
		w.Header().Set("Content-Type", avatar.ContentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(avatar.Data)))
		w.Write(avatar.Data)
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
	case errors.Is(err, ErrInvalidPreferences), errors.Is(err, ErrInvalidDisplayName):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
	case errors.Is(err, ErrAvatarTooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse{Error: err.Error()})
	case errors.Is(err, ErrInvalidAvatar):
		writeJSON(w, http.StatusUnsupportedMediaType, errorResponse{Error: err.Error()})
	case errors.Is(err, ErrNoAvatar):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "sin foto de perfil"})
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
