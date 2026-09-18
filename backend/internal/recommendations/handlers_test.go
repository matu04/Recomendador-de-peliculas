package recommendations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/auth"
)

type fakeService struct {
	createResult Request
	createErr    error
	getResult    Request
	getErr       error
}

func (f *fakeService) CreateRequest(ctx context.Context, userID uuid.UUID) (Request, error) {
	return f.createResult, f.createErr
}

func (f *fakeService) GetStatus(ctx context.Context, userID, requestID uuid.UUID) (Request, error) {
	return f.getResult, f.getErr
}

func authenticated(t *testing.T, handler http.HandlerFunc) (wrapped http.Handler, secret []byte, userID uuid.UUID) {
	t.Helper()
	secret = []byte("test-secret")
	userID = uuid.New()
	wrapped = auth.RequireAuth(secret)(handler)
	return wrapped, secret, userID
}

func withBearer(req *http.Request, secret []byte, userID uuid.UUID) *http.Request {
	token, _, _ := auth.GenerateToken(userID, secret, time.Hour)
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func TestCreateRequestHandler_Success(t *testing.T) {
	id := uuid.New()
	svc := &fakeService{createResult: Request{ID: id, Status: StatusPending}}
	handler, secret, userID := authenticated(t, CreateRequestHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodPost, "/api/v1/recommendations", nil), secret, userID)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status esperado %d, recibido %d: %s", http.StatusAccepted, rec.Code, rec.Body.String())
	}

	var resp createResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if resp.RequestID != id.String() || resp.Status != "PENDING" {
		t.Fatalf("respuesta inesperada: %+v", resp)
	}
}

func TestCreateRequestHandler_EnqueueFailure_Maps503WithRequestID(t *testing.T) {
	id := uuid.New()
	svc := &fakeService{createResult: Request{ID: id, Status: StatusFailed}, createErr: ErrEnqueueFailed}
	handler, secret, userID := authenticated(t, CreateRequestHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodPost, "/api/v1/recommendations", nil), secret, userID)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status esperado %d, recibido %d", http.StatusServiceUnavailable, rec.Code)
	}

	var resp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if resp.RequestID != id.String() {
		t.Fatalf("se esperaba request_id %v en el error, fue %q", id, resp.RequestID)
	}
}

func TestCreateRequestHandler_UnexpectedError_Maps500(t *testing.T) {
	svc := &fakeService{createErr: errNonSentinel("db down")}
	handler, secret, userID := authenticated(t, CreateRequestHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodPost, "/api/v1/recommendations", nil), secret, userID)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status esperado %d, recibido %d", http.StatusInternalServerError, rec.Code)
	}
	if strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("no debe filtrarse el detalle interno del error: %s", rec.Body.String())
	}
}

func TestCreateRequestHandler_NoUserIDInContext(t *testing.T) {
	svc := &fakeService{}
	handler := CreateRequestHandler(svc)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/recommendations", nil)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestGetStatusHandler_Success(t *testing.T) {
	id := uuid.New()
	svc := &fakeService{getResult: Request{
		ID: id, Status: StatusProcessing, Attempts: 1,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}}
	handler, secret, userID := authenticated(t, GetStatusHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/"+id.String(), nil), secret, userID)
	req.SetPathValue("request_id", id.String())
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado %d, recibido %d: %s", http.StatusOK, rec.Code, rec.Body.String())
	}

	var resp statusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if resp.RequestID != id.String() || resp.Status != "PROCESSING" || resp.Attempts != 1 {
		t.Fatalf("respuesta inesperada: %+v", resp)
	}
	if strings.Contains(rec.Body.String(), `"recommendation"`) {
		t.Fatalf("este checkpoint no debe incluir el campo recommendation: %s", rec.Body.String())
	}
}

func TestGetStatusHandler_NullLastError(t *testing.T) {
	id := uuid.New()
	svc := &fakeService{getResult: Request{ID: id, Status: StatusPending, LastError: nil}}
	handler, secret, userID := authenticated(t, GetStatusHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/"+id.String(), nil), secret, userID)
	req.SetPathValue("request_id", id.String())
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if !strings.Contains(rec.Body.String(), `"last_error":null`) {
		t.Fatalf("se esperaba last_error null, fue: %s", rec.Body.String())
	}
}

func TestGetStatusHandler_InvalidUUID(t *testing.T) {
	svc := &fakeService{}
	handler, secret, userID := authenticated(t, GetStatusHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/no-es-un-uuid", nil), secret, userID)
	req.SetPathValue("request_id", "no-es-un-uuid")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
}

func TestGetStatusHandler_NotFound(t *testing.T) {
	svc := &fakeService{getErr: ErrNotFound}
	handler, secret, userID := authenticated(t, GetStatusHandler(svc))

	id := uuid.New()
	req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/"+id.String(), nil), secret, userID)
	req.SetPathValue("request_id", id.String())
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status esperado %d, recibido %d", http.StatusNotFound, rec.Code)
	}
}

func TestGetStatusHandler_NoUserIDInContext(t *testing.T) {
	svc := &fakeService{}
	handler := GetStatusHandler(svc)

	id := uuid.New()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/"+id.String(), nil)
	req.SetPathValue("request_id", id.String())
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}

// errNonSentinel simula un error de servicio que no es ninguno de los
// sentinel errors de negocio.
type errNonSentinel string

func (e errNonSentinel) Error() string { return string(e) }
