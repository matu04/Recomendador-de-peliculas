package auth

import (
	"encoding/json"
	"errors"
	"net/http"

	"backend/internal/users"
)

// maxRequestBodyBytes acota el tamaño de los bodies de register/login.
// El payload real (dos strings cortos) nunca se acerca a este límite; existe
// para que un cliente no pueda forzar al servidor a leer un body arbitrariamente
// grande antes de que la decodificación JSON pueda fallar.
const maxRequestBodyBytes = 4 << 10 // 4 KiB

type registerRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type registerResponse struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginResponse struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func RegisterHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

		var req registerRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "cuerpo de la petición inválido"})
			return
		}

		user, err := svc.Register(r.Context(), req.Username, req.Password)
		if err != nil {
			switch {
			case errors.Is(err, ErrInvalidInput):
				writeJSON(w, http.StatusBadRequest, errorResponse{Error: "username o password no cumplen los requisitos"})
			case errors.Is(err, users.ErrUsernameTaken):
				writeJSON(w, http.StatusConflict, errorResponse{Error: "username ya registrado"})
			default:
				writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			}
			return
		}

		writeJSON(w, http.StatusCreated, registerResponse{ID: user.ID.String(), Username: user.Username})
	}
}

func LoginHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

		var req loginRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "cuerpo de la petición inválido"})
			return
		}

		token, expiresAt, err := svc.Login(r.Context(), req.Username, req.Password)
		if err != nil {
			switch {
			case errors.Is(err, ErrInvalidCredentials):
				writeJSON(w, http.StatusUnauthorized, errorResponse{Error: "credenciales inválidas"})
			default:
				writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "error interno"})
			}
			return
		}

		writeJSON(w, http.StatusOK, loginResponse{
			Token:     token,
			ExpiresAt: expiresAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
