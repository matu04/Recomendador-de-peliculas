package recommendations

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"backend/internal/auth"
)

// ---- Service ----

func feedbackService(repo *fakeRepository) *Service {
	return NewService(repo, &fakeQueue{}, &fakeFavorites{count: 5}, 5)
}

func TestService_SetFeedback_OnlyOnOwnCompletedRequest(t *testing.T) {
	cases := []struct {
		name    string
		repo    *fakeRepository
		want    error
		reaches bool // si debe llegar a escribir
	}{
		{"completada propia", &fakeRepository{getResult: RequestView{Request: Request{Status: StatusCompleted}}, setFeedbackOK: true}, nil, true},
		{"ajena o inexistente", &fakeRepository{getErr: ErrNotFound}, ErrNotFound, false},
		{"pendiente", &fakeRepository{getResult: RequestView{Request: Request{Status: StatusPending}}}, ErrNotCompleted, false},
		{"en proceso", &fakeRepository{getResult: RequestView{Request: Request{Status: StatusProcessing}}}, ErrNotCompleted, false},
		{"fallida", &fakeRepository{getResult: RequestView{Request: Request{Status: StatusFailed}}}, ErrNotCompleted, false},
		{"la sentencia no afectó filas", &fakeRepository{getResult: RequestView{Request: Request{Status: StatusCompleted}}, setFeedbackOK: false}, ErrNotFound, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := feedbackService(c.repo).SetFeedback(t.Context(), uuid.New(), uuid.New(), true)
			if !errors.Is(err, c.want) && !(c.want == nil && err == nil) {
				t.Fatalf("esperado %v, fue %v", c.want, err)
			}
			if got := c.repo.setFeedbackCalls == 1; got != c.reaches {
				t.Fatalf("escritura: esperado %v, fue %v", c.reaches, got)
			}
		})
	}
}

func TestService_ClearFeedback_SameOwnershipAndStateRules(t *testing.T) {
	repo := &fakeRepository{getErr: ErrNotFound}
	if err := feedbackService(repo).ClearFeedback(t.Context(), uuid.New(), uuid.New()); !errors.Is(err, ErrNotFound) || repo.clearFeedbackCall != 0 {
		t.Fatalf("ajena: %v (escrituras %d)", err, repo.clearFeedbackCall)
	}
	repo = &fakeRepository{getResult: RequestView{Request: Request{Status: StatusFailed}}}
	if err := feedbackService(repo).ClearFeedback(t.Context(), uuid.New(), uuid.New()); !errors.Is(err, ErrNotCompleted) {
		t.Fatalf("no completada: %v", err)
	}
	repo = &fakeRepository{getResult: RequestView{Request: Request{Status: StatusCompleted}}}
	if err := feedbackService(repo).ClearFeedback(t.Context(), uuid.New(), uuid.New()); err != nil || repo.clearFeedbackCall != 1 {
		t.Fatalf("completada propia: %v", err)
	}
}

// ---- Handlers ----

func feedbackMux(svc *fakeService, secret []byte) *http.ServeMux {
	requireAuth := auth.RequireAuth(secret)
	mux := http.NewServeMux()
	mux.Handle("PUT /api/v1/recommendations/{request_id}/feedback", requireAuth(SetFeedbackHandler(svc)))
	mux.Handle("DELETE /api/v1/recommendations/{request_id}/feedback", requireAuth(ClearFeedbackHandler(svc)))
	return mux
}

func doFeedback(mux *http.ServeMux, method, id, body string, secret []byte, user uuid.UUID) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/recommendations/"+id+"/feedback", strings.NewReader(body))
	if user != uuid.Nil {
		withBearer(req, secret, user)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestSetFeedbackHandler_TrueAndFalse(t *testing.T) {
	secret := []byte("s")
	user, requestID := uuid.New(), uuid.New()
	svc := &fakeService{}
	mux := feedbackMux(svc, secret)

	for _, want := range []bool{true, false} {
		body := `{"interested":true}`
		if !want {
			body = `{"interested":false}`
		}
		rec := doFeedback(mux, "PUT", requestID.String(), body, secret, user)
		if rec.Code != http.StatusOK {
			t.Fatalf("interested=%v: %d %s", want, rec.Code, rec.Body.String())
		}
		var resp feedbackResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("body inválido: %v", err)
		}
		if resp.Feedback == nil || *resp.Feedback != want || resp.RequestID != requestID.String() {
			t.Fatalf("respuesta inesperada: %+v", resp)
		}
	}
	if svc.feedbackUserID != user || svc.feedbackRequestID != requestID || len(svc.feedbackInterested) != 2 || !svc.feedbackInterested[0] || svc.feedbackInterested[1] {
		t.Fatalf("el user_id sale del token y el request_id del path: %+v", svc)
	}
}

func TestSetFeedbackHandler_BadBodies_Are400(t *testing.T) {
	secret := []byte("s")
	user := uuid.New()
	for _, body := range []string{``, `{}`, `{"interested":null}`, `{"interested":"si"}`, `{"interested":1}`, `no json`, `{"interested":true,"user_id":"x"}`, `{"interested":true,"note":"texto"}`} {
		svc := &fakeService{}
		rec := doFeedback(feedbackMux(svc, secret), "PUT", uuid.NewString(), body, secret, user)
		if rec.Code != http.StatusBadRequest || len(svc.feedbackInterested) != 0 {
			t.Errorf("body %q: esperado 400 sin escribir, fue %d", body, rec.Code)
		}
	}
	rec := doFeedback(feedbackMux(&fakeService{}, secret), "PUT", "no-es-uuid", `{"interested":true}`, secret, user)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("request_id inválido: %d", rec.Code)
	}
}

func TestFeedbackHandlers_RequireAuthentication(t *testing.T) {
	secret := []byte("s")
	mux := feedbackMux(&fakeService{}, secret)
	for _, method := range []string{"PUT", "DELETE"} {
		if rec := doFeedback(mux, method, uuid.NewString(), `{"interested":true}`, secret, uuid.Nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s sin token: %d", method, rec.Code)
		}
	}
}

func TestFeedbackHandlers_ErrorMapping(t *testing.T) {
	secret := []byte("s")
	user := uuid.New()
	cases := []struct {
		err  error
		want int
	}{
		{ErrNotFound, http.StatusNotFound},
		{ErrNotCompleted, http.StatusConflict},
		{errors.New("detalle interno secreto"), http.StatusInternalServerError},
	}
	for _, c := range cases {
		for _, method := range []string{"PUT", "DELETE"} {
			svc := &fakeService{feedbackErr: c.err}
			rec := doFeedback(feedbackMux(svc, secret), method, uuid.NewString(), `{"interested":true}`, secret, user)
			if rec.Code != c.want || strings.Contains(rec.Body.String(), "secreto") {
				t.Errorf("%s con %v: esperado %d sin detalle, fue %d %s", method, c.err, c.want, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestClearFeedbackHandler_Returns204(t *testing.T) {
	secret := []byte("s")
	user, id := uuid.New(), uuid.New()
	svc := &fakeService{}
	rec := doFeedback(feedbackMux(svc, secret), "DELETE", id.String(), "", secret, user)
	if rec.Code != http.StatusNoContent || svc.clearCalls != 1 || svc.feedbackUserID != user || svc.feedbackRequestID != id {
		t.Fatalf("%d %+v", rec.Code, svc)
	}
}

func TestToRequestResponse_FeedbackTrueFalseNull(t *testing.T) {
	yes, no := true, false
	for name, c := range map[string]struct {
		feedback *bool
		want     string
	}{"true": {&yes, `"feedback":true`}, "false": {&no, `"feedback":false`}, "null": {nil, `"feedback":null`}} {
		rec := httptest.NewRecorder()
		writeJSON(rec, 200, toRequestResponse(RequestView{Feedback: c.feedback}))
		if !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: falta %s en %s", name, c.want, rec.Body.String())
		}
	}
}
