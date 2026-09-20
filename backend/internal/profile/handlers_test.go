package profile

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/auth"
	"backend/internal/users"
)

type fakeService struct {
	me       Me
	meErr    error
	prefs    Preferences
	found    bool
	getErr   error
	saveErr  error
	savedIn  Preferences
	calledBy uuid.UUID

	identity    Identity
	identityErr error
	avatar      Avatar
	avatarErr   error
	gotName     *string
	gotBytes    []byte
	removed     int
}

func (f *fakeService) UpdateDisplayName(ctx context.Context, userID uuid.UUID, raw *string) (Identity, error) {
	f.calledBy, f.gotName = userID, raw
	return f.identity, f.identityErr
}

func (f *fakeService) SetAvatar(ctx context.Context, userID uuid.UUID, data []byte) (Identity, error) {
	f.calledBy, f.gotBytes = userID, data
	return f.identity, f.identityErr
}

func (f *fakeService) RemoveAvatar(ctx context.Context, userID uuid.UUID) (Identity, error) {
	f.calledBy = userID
	f.removed++
	return f.identity, f.identityErr
}

func (f *fakeService) GetAvatar(ctx context.Context, userID uuid.UUID) (Avatar, error) {
	f.calledBy = userID
	return f.avatar, f.avatarErr
}

func (f *fakeService) Me(ctx context.Context, userID uuid.UUID) (Me, error) {
	f.calledBy = userID
	return f.me, f.meErr
}

func (f *fakeService) GetPreferences(ctx context.Context, userID uuid.UUID) (Preferences, bool, error) {
	f.calledBy = userID
	return f.prefs, f.found, f.getErr
}

func (f *fakeService) SavePreferences(ctx context.Context, userID uuid.UUID, prefs Preferences) (Preferences, error) {
	f.calledBy, f.savedIn = userID, prefs
	return prefs, f.saveErr
}

var testSecret = []byte("test-secret")

func serve(t *testing.T, handler http.HandlerFunc, method, body string, userID uuid.UUID, withToken bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/me", strings.NewReader(body))
	if withToken {
		token, _, _ := auth.GenerateToken(userID, testSecret, time.Hour)
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	auth.RequireAuth(testSecret)(handler).ServeHTTP(rec, req)
	return rec
}

func TestMeHandler_ReturnsStateOfTheAuthenticatedUser(t *testing.T) {
	userID := uuid.New()
	svc := &fakeService{me: Me{ID: userID, Username: "mateo", FavoritesCount: 3, MinFavorites: 5, HasPreferences: true}}

	rec := serve(t, MeHandler(svc), http.MethodGet, "", userID, true)

	if rec.Code != http.StatusOK || svc.calledBy != userID {
		t.Fatalf("esperado 200 para el usuario del token, fue %d (llamado por %v)", rec.Code, svc.calledBy)
	}
	var body meResponse
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Username != "mateo" || body.FavoritesCount != 3 || body.MinFavorites != 5 || !body.HasPreferences || body.OnboardingCompleted {
		t.Fatalf("body inesperado: %+v", body)
	}
}

func TestHandlers_RequireAuthentication(t *testing.T) {
	svc := &fakeService{}
	handlers := map[string]struct {
		handler http.HandlerFunc
		method  string
	}{
		"me":        {MeHandler(svc), http.MethodGet},
		"get prefs": {GetPreferencesHandler(svc), http.MethodGet},
		"put prefs": {PutPreferencesHandler(svc), http.MethodPut},
	}
	for name, h := range handlers {
		if rec := serve(t, h.handler, h.method, "{}", uuid.New(), false); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s sin token: esperado 401, fue %d", name, rec.Code)
		}
	}
	if svc.calledBy != uuid.Nil {
		t.Fatal("sin token no debe llegar al servicio")
	}
}

func TestGetPreferencesHandler_NotConfigured(t *testing.T) {
	svc := &fakeService{}

	rec := serve(t, GetPreferencesHandler(svc), http.MethodGet, "", uuid.New(), true)

	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"favorite_genre_ids":[]`) ||
		!strings.Contains(body, `"avoided_genre_ids":[]`) || !strings.Contains(body, `"configured":false`) {
		t.Fatalf("respuesta inesperada: %d %s", rec.Code, body)
	}
}

func TestPutPreferencesHandler_SavesForTheTokenUser(t *testing.T) {
	userID := uuid.New()
	svc := &fakeService{}
	body := `{"favorite_genre_ids":[28,12],"avoided_genre_ids":[27],"taste_description":"ciencia ficción"}`

	rec := serve(t, PutPreferencesHandler(svc), http.MethodPut, body, userID, true)

	if rec.Code != http.StatusOK || svc.calledBy != userID {
		t.Fatalf("esperado 200 para el usuario del token, fue %d", rec.Code)
	}
	if len(svc.savedIn.FavoriteGenreIDs) != 2 || svc.savedIn.AvoidedGenreIDs[0] != 27 || svc.savedIn.TasteDescription != "ciencia ficción" {
		t.Fatalf("el servicio recibió algo inesperado: %+v", svc.savedIn)
	}
	if !strings.Contains(rec.Body.String(), `"configured":true`) {
		t.Fatalf("la respuesta debe indicar configured=true: %s", rec.Body.String())
	}
}

func TestPutPreferencesHandler_RejectsMalformedBodies(t *testing.T) {
	cases := map[string]string{
		"no es JSON":            `no es json`,
		"campo desconocido":     `{"favorite_genre_ids":[1],"is_admin":true}`,
		"tipo incorrecto":       `{"favorite_genre_ids":"acción"}`,
		"body demasiado grande": `{"taste_description":"` + strings.Repeat("a", maxPreferencesBodyBytes) + `"}`,
	}
	for name, body := range cases {
		svc := &fakeService{}
		if rec := serve(t, PutPreferencesHandler(svc), http.MethodPut, body, uuid.New(), true); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: esperado 400, fue %d", name, rec.Code)
		}
		if svc.calledBy != uuid.Nil {
			t.Errorf("%s: un body inválido no debe llegar al servicio", name)
		}
	}
}

func TestHandlers_ErrorMapping(t *testing.T) {
	cases := map[string]struct {
		err    error
		status int
	}{
		"preferencias inválidas": {invalid("motivo"), http.StatusBadRequest},
		"usuario inexistente":    {users.ErrNotFound, http.StatusUnauthorized},
		"error inesperado":       {errors.New("boom"), http.StatusInternalServerError},
	}
	for name, tc := range cases {
		rec := serve(t, PutPreferencesHandler(&fakeService{saveErr: tc.err}), http.MethodPut, `{}`, uuid.New(), true)
		if rec.Code != tc.status {
			t.Errorf("%s: esperado %d, fue %d", name, tc.status, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "boom") {
			t.Errorf("%s: no se debe filtrar el detalle de un error inesperado", name)
		}
	}
}
