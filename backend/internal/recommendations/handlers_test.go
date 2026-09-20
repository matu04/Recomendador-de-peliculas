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
	localizeLanguage string

	createResult Request
	createErr    error
	createParams RequestParams

	getResult RequestView
	getErr    error
	// Argumentos con que el handler llamó al servicio (para verificar que el
	// user_id sale del token y el request_id del path).
	getUserID    uuid.UUID
	getRequestID uuid.UUID

	listResult []RequestView
	listErr    error
	listUserID uuid.UUID
	listCalls  int

	feedbackErr        error
	feedbackUserID     uuid.UUID
	feedbackRequestID  uuid.UUID
	feedbackInterested []bool // un elemento por SetFeedback
	clearCalls         int
}

func (f *fakeService) SetFeedback(ctx context.Context, userID, requestID uuid.UUID, interested bool) error {
	f.feedbackUserID, f.feedbackRequestID = userID, requestID
	f.feedbackInterested = append(f.feedbackInterested, interested)
	return f.feedbackErr
}

func (f *fakeService) ClearFeedback(ctx context.Context, userID, requestID uuid.UUID) error {
	f.feedbackUserID, f.feedbackRequestID = userID, requestID
	f.clearCalls++
	return f.feedbackErr
}

func (f *fakeService) CreateRequest(ctx context.Context, userID uuid.UUID, params RequestParams) (Request, error) {
	f.createParams = params
	return f.createResult, f.createErr
}

func (f *fakeService) GetRequest(ctx context.Context, userID, requestID uuid.UUID) (RequestView, error) {
	f.getUserID, f.getRequestID = userID, requestID
	return f.getResult, f.getErr
}

func (f *fakeService) ListRequests(ctx context.Context, userID uuid.UUID) ([]RequestView, error) {
	f.listUserID = userID
	f.listCalls++
	return f.listResult, f.listErr
}

func (f *fakeService) Localize(ctx context.Context, views []RequestView, language string) {
	f.localizeLanguage = language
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

func TestCreateRequestHandler_NotEnoughFavorites_Maps422WithStableCode(t *testing.T) {
	svc := &fakeService{createErr: &NotEnoughFavoritesError{Current: 3, Required: 5}}
	handler, secret, userID := authenticated(t, CreateRequestHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodPost, "/api/v1/recommendations", nil), secret, userID)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("esperado 422, fue %d: %s", rec.Code, rec.Body.String())
	}
	var body notEnoughFavoritesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if body.Code != "not_enough_favorites" || body.Required != 5 || body.Current != 3 || body.Error == "" {
		t.Fatalf("body inesperado: %+v", body)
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

// getRequestBody ejecuta GetRequestHandler con un JWT válido y devuelve la respuesta.
func getRequestBody(t *testing.T, svc *fakeService, id uuid.UUID) (*httptest.ResponseRecorder, uuid.UUID) {
	t.Helper()
	handler, secret, userID := authenticated(t, GetRequestHandler(svc))
	req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/"+id.String(), nil), secret, userID)
	req.SetPathValue("request_id", id.String())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec, userID
}

func viewOf(status Status, attempts int, lastError *string, rec *Recommendation) RequestView {
	return RequestView{
		Request: Request{
			ID: uuid.New(), UserID: uuid.New(), Status: status, Attempts: attempts, LastError: lastError,
			CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), UpdatedAt: time.Date(2026, 1, 2, 3, 5, 6, 0, time.UTC),
		},
		Recommendation: rec,
	}
}

func stringPtr(s string) *string { return &s }

// Cada estado no COMPLETED devuelve recommendation null (la clave SIEMPRE está).
func TestGetRequestHandler_NonCompletedStatuses_RecommendationIsNull(t *testing.T) {
	failedMsg := "No se pudo generar la recomendación tras varios intentos."
	retryMsg := "No se pudo generar la recomendación en este intento; se reintentará."
	cases := map[Status]*string{
		StatusPending:    nil,
		StatusProcessing: nil,
		StatusRetrying:   &retryMsg,
		StatusFailed:     &failedMsg,
	}
	for status, lastError := range cases {
		t.Run(string(status), func(t *testing.T) {
			view := viewOf(status, 2, lastError, nil)
			svc := &fakeService{getResult: view}

			rec, _ := getRequestBody(t, svc, view.ID)
			if rec.Code != http.StatusOK {
				t.Fatalf("status esperado 200, fue %d: %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"recommendation":null`) {
				t.Fatalf("la clave recommendation debe estar presente con null: %s", rec.Body.String())
			}
			var resp requestResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("body no es JSON válido: %v", err)
			}
			if resp.Status != string(status) || resp.Attempts != 2 || resp.Recommendation != nil {
				t.Fatalf("respuesta inesperada: %+v", resp)
			}
		})
	}
}

func TestGetRequestHandler_Completed_IncludesRecommendation(t *testing.T) {
	poster := "/aOIuZAjPaRIE6CMzbazvcHuHXDc.jpg"
	view := viewOf(StatusCompleted, 1, nil, &Recommendation{
		TMDBMovieID: 603, Title: "The Matrix", PosterPath: &poster, Reasoning: "Porque te gustó la ciencia ficción.",
	})
	svc := &fakeService{getResult: view}

	rec, _ := getRequestBody(t, svc, view.ID)

	if rec.Code != http.StatusOK {
		t.Fatalf("status esperado 200, fue %d: %s", rec.Code, rec.Body.String())
	}
	var resp requestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	want := &recommendationResponse{TMDBMovieID: 603, Title: "The Matrix", PosterPath: &poster, Reasoning: "Porque te gustó la ciencia ficción."}
	if resp.Status != "COMPLETED" || resp.Recommendation == nil || *resp.Recommendation.PosterPath != *want.PosterPath ||
		resp.Recommendation.TMDBMovieID != 603 || resp.Recommendation.Title != want.Title || resp.Recommendation.Reasoning != want.Reasoning {
		t.Fatalf("respuesta inesperada: %+v / %+v", resp, resp.Recommendation)
	}
	if resp.CreatedAt != "2026-01-02T03:04:05Z" || resp.UpdatedAt != "2026-01-02T03:05:06Z" {
		t.Fatalf("fechas RFC3339 UTC esperadas, fueron %s / %s", resp.CreatedAt, resp.UpdatedAt)
	}
}

// poster_path null dentro de la recomendación se conserva como null.
func TestGetRequestHandler_Completed_NullPosterPath(t *testing.T) {
	view := viewOf(StatusCompleted, 1, nil, &Recommendation{TMDBMovieID: 1, Title: "Sin poster", PosterPath: nil, Reasoning: "x"})
	rec, _ := getRequestBody(t, &fakeService{getResult: view}, view.ID)

	if !strings.Contains(rec.Body.String(), `"poster_path":null`) {
		t.Fatalf("poster_path debe ser null: %s", rec.Body.String())
	}
}

func TestGetRequestHandler_NullLastError(t *testing.T) {
	view := viewOf(StatusPending, 0, nil, nil)
	rec, _ := getRequestBody(t, &fakeService{getResult: view}, view.ID)

	if !strings.Contains(rec.Body.String(), `"last_error":null`) {
		t.Fatalf("se esperaba last_error null, fue: %s", rec.Body.String())
	}
}

// El handler pasa al servicio el user_id DEL TOKEN y el request_id del path;
// el cliente no puede elegir el user_id.
func TestGetRequestHandler_PassesTokenUserIDAndPathRequestID(t *testing.T) {
	view := viewOf(StatusPending, 0, nil, nil)
	svc := &fakeService{getResult: view}

	_, tokenUserID := getRequestBody(t, svc, view.ID)

	if svc.getUserID != tokenUserID {
		t.Fatalf("el user_id debe salir del token: esperado %v, fue %v", tokenUserID, svc.getUserID)
	}
	if svc.getRequestID != view.ID {
		t.Fatalf("request_id inesperado: %v", svc.getRequestID)
	}
}

// El JSON no expone datos internos (user_id).
func TestGetRequestHandler_DoesNotExposeUserID(t *testing.T) {
	view := viewOf(StatusPending, 0, nil, nil)
	rec, _ := getRequestBody(t, &fakeService{getResult: view}, view.ID)

	if strings.Contains(rec.Body.String(), "user_id") || strings.Contains(rec.Body.String(), view.UserID.String()) {
		t.Fatalf("la respuesta no debe exponer user_id: %s", rec.Body.String())
	}
}

func TestGetRequestHandler_InvalidUUID(t *testing.T) {
	svc := &fakeService{}
	handler, secret, userID := authenticated(t, GetRequestHandler(svc))

	req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/no-es-un-uuid", nil), secret, userID)
	req.SetPathValue("request_id", "no-es-un-uuid")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status esperado %d, recibido %d", http.StatusBadRequest, rec.Code)
	}
	if svc.getRequestID != uuid.Nil {
		t.Fatal("con un UUID inválido no debe llamarse al servicio")
	}
}

func TestGetRequestHandler_NotFound(t *testing.T) {
	rec, _ := getRequestBody(t, &fakeService{getErr: ErrNotFound}, uuid.New())

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status esperado %d, recibido %d", http.StatusNotFound, rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"error":"solicitud no encontrada"}` {
		t.Fatalf("body inesperado: %s", rec.Body.String())
	}
}

// COMPLETED sin recomendación: violación de la invariante => 500 genérico, sin
// exponer ningún detalle interno.
func TestGetRequestHandler_InconsistentState_Maps500WithoutDetails(t *testing.T) {
	rec, _ := getRequestBody(t, &fakeService{getErr: ErrInconsistentState}, uuid.New())

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status esperado 500, recibido %d", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"error":"error interno"}` {
		t.Fatalf("el 500 debe ser el error genérico: %s", rec.Body.String())
	}
	for _, leak := range []string{"COMPLETED", "recomendación", "inconsist"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Fatalf("el cuerpo no debe filtrar detalles internos (%q): %s", leak, rec.Body.String())
		}
	}
}

func TestGetRequestHandler_UnexpectedError_Maps500WithoutDetails(t *testing.T) {
	rec, _ := getRequestBody(t, &fakeService{getErr: errNonSentinel("conexión rechazada a postgres:5432 password=secreto")}, uuid.New())

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status esperado 500, recibido %d", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"error":"error interno"}` || strings.Contains(rec.Body.String(), "secreto") {
		t.Fatalf("el 500 no debe filtrar detalles: %s", rec.Body.String())
	}
}

func TestGetRequestHandler_NoUserIDInContext(t *testing.T) {
	svc := &fakeService{}
	handler := GetRequestHandler(svc)

	id := uuid.New()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/"+id.String(), nil)
	req.SetPathValue("request_id", id.String())
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status esperado %d, recibido %d", http.StatusUnauthorized, rec.Code)
	}
}

// Sin JWT la ruta responde 401 y el servicio ni se entera.
func TestGetRequestHandler_WithoutToken_Unauthorized(t *testing.T) {
	svc := &fakeService{}
	handler, _, _ := authenticated(t, GetRequestHandler(svc))

	id := uuid.New()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/"+id.String(), nil)
	req.SetPathValue("request_id", id.String())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized || svc.getRequestID != uuid.Nil {
		t.Fatalf("esperado 401 sin llamar al servicio, fue %d (id=%v)", rec.Code, svc.getRequestID)
	}
}

// ---------------------------------------------------------------------------
// Historial: GET /api/v1/recommendations
// ---------------------------------------------------------------------------

func listBody(t *testing.T, svc *fakeService) (*httptest.ResponseRecorder, uuid.UUID) {
	t.Helper()
	handler, secret, userID := authenticated(t, ListRequestsHandler(svc))
	req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/recommendations", nil), secret, userID)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec, userID
}

func TestListRequestsHandler_Empty_ReturnsEmptyArrayNotNull(t *testing.T) {
	for name, result := range map[string][]RequestView{"nil": nil, "vacío": {}} {
		t.Run(name, func(t *testing.T) {
			rec, _ := listBody(t, &fakeService{listResult: result})

			if rec.Code != http.StatusOK {
				t.Fatalf("status esperado 200, fue %d", rec.Code)
			}
			if strings.TrimSpace(rec.Body.String()) != `{"requests":[]}` {
				t.Fatalf("un historial vacío debe ser exactamente {\"requests\":[]}: %s", rec.Body.String())
			}
		})
	}
}

// Estados mezclados: cada ítem conserva su estado y su recomendación (o null),
// y el orden que entrega el servicio (newest-first) se respeta.
func TestListRequestsHandler_MixedStatuses_PreservesOrderAndRecommendations(t *testing.T) {
	completed := viewOf(StatusCompleted, 1, nil, &Recommendation{TMDBMovieID: 603, Title: "The Matrix", Reasoning: "motivo"})
	processing := viewOf(StatusProcessing, 1, nil, nil)
	failed := viewOf(StatusFailed, 4, stringPtr("No se pudo generar la recomendación tras varios intentos."), nil)
	pending := viewOf(StatusPending, 0, nil, nil)
	retrying := viewOf(StatusRetrying, 2, stringPtr("reintentará"), nil)
	ordered := []RequestView{completed, processing, failed, pending, retrying}

	rec, _ := listBody(t, &fakeService{listResult: ordered})

	var resp listResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body no es JSON válido: %v", err)
	}
	if len(resp.Requests) != len(ordered) {
		t.Fatalf("esperados %d ítems, hubo %d", len(ordered), len(resp.Requests))
	}
	for i, want := range ordered {
		got := resp.Requests[i]
		if got.RequestID != want.ID.String() || got.Status != string(want.Status) {
			t.Errorf("ítem %d: esperado %s/%s, fue %s/%s", i, want.ID, want.Status, got.RequestID, got.Status)
		}
		if (want.Recommendation == nil) != (got.Recommendation == nil) {
			t.Errorf("ítem %d (%s): recommendation esperada nil=%v, fue nil=%v", i, want.Status, want.Recommendation == nil, got.Recommendation == nil)
		}
	}
	if resp.Requests[0].Recommendation == nil || resp.Requests[0].Recommendation.Title != "The Matrix" {
		t.Errorf("el ítem COMPLETED debe incluir su recomendación: %+v", resp.Requests[0])
	}
	// Cada ítem trae la clave recommendation (null cuando corresponde).
	if n := strings.Count(rec.Body.String(), `"recommendation":`); n != len(ordered) {
		t.Errorf("todos los ítems deben incluir la clave recommendation (%d), hay %d", len(ordered), n)
	}
}

// Los ítems del historial tienen exactamente la misma forma que el GET
// individual: un único modelo para el frontend.
func TestListRequestsHandler_ItemShapeMatchesGetRequest(t *testing.T) {
	view := viewOf(StatusCompleted, 1, nil, &Recommendation{TMDBMovieID: 603, Title: "The Matrix", Reasoning: "motivo"})

	single, _ := getRequestBody(t, &fakeService{getResult: view}, view.ID)
	list, _ := listBody(t, &fakeService{listResult: []RequestView{view}})

	var singleJSON map[string]any
	var listJSON struct {
		Requests []map[string]any `json:"requests"`
	}
	if err := json.Unmarshal(single.Body.Bytes(), &singleJSON); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listJSON); err != nil {
		t.Fatal(err)
	}
	if len(listJSON.Requests) != 1 {
		t.Fatalf("esperado un ítem, hubo %d", len(listJSON.Requests))
	}
	if !equalJSON(singleJSON, listJSON.Requests[0]) {
		t.Fatalf("el ítem del historial debe ser idéntico al GET individual:\n%v\n%v", singleJSON, listJSON.Requests[0])
	}
}

func equalJSON(a, b map[string]any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Una inconsistencia aislada no rompe el historial: el ítem se conserva con
// recommendation null (el servicio ya la logueó).
func TestListRequestsHandler_InconsistentItem_KeptWithNullRecommendation(t *testing.T) {
	good := viewOf(StatusCompleted, 1, nil, &Recommendation{TMDBMovieID: 1, Title: "Buena", Reasoning: "x"})
	broken := viewOf(StatusCompleted, 1, nil, nil) // COMPLETED sin recomendación

	rec, _ := listBody(t, &fakeService{listResult: []RequestView{good, broken}})

	if rec.Code != http.StatusOK {
		t.Fatalf("una inconsistencia aislada no debe fallar la colección: %d %s", rec.Code, rec.Body.String())
	}
	var resp listResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Requests) != 2 || resp.Requests[0].Recommendation == nil || resp.Requests[1].Recommendation != nil {
		t.Fatalf("esperados 2 ítems (con y sin recomendación): %+v", resp.Requests)
	}
	if resp.Requests[1].Status != "COMPLETED" {
		t.Fatalf("el ítem inconsistente conserva su estado: %+v", resp.Requests[1])
	}
}

func TestListRequestsHandler_PassesTokenUserID(t *testing.T) {
	svc := &fakeService{}
	_, tokenUserID := listBody(t, svc)

	if svc.listUserID != tokenUserID {
		t.Fatalf("el user_id debe salir del token: esperado %v, fue %v", tokenUserID, svc.listUserID)
	}
}

func TestListRequestsHandler_ServiceError_Maps500WithoutDetails(t *testing.T) {
	rec, _ := listBody(t, &fakeService{listErr: errNonSentinel("fallo en postgres password=secreto")})

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status esperado 500, fue %d", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"error":"error interno"}` || strings.Contains(rec.Body.String(), "secreto") {
		t.Fatalf("el 500 no debe filtrar detalles: %s", rec.Body.String())
	}
}

func TestListRequestsHandler_NoUserIDInContext(t *testing.T) {
	svc := &fakeService{}
	rec := httptest.NewRecorder()
	ListRequestsHandler(svc)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/recommendations", nil))

	if rec.Code != http.StatusUnauthorized || svc.listCalls != 0 {
		t.Fatalf("esperado 401 sin llamar al servicio, fue %d (llamadas=%d)", rec.Code, svc.listCalls)
	}
}

func TestListRequestsHandler_WithoutToken_Unauthorized(t *testing.T) {
	svc := &fakeService{}
	handler, _, _ := authenticated(t, ListRequestsHandler(svc))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/recommendations", nil))

	if rec.Code != http.StatusUnauthorized || svc.listCalls != 0 {
		t.Fatalf("esperado 401 sin llamar al servicio, fue %d (llamadas=%d)", rec.Code, svc.listCalls)
	}
}

// errNonSentinel simula un error de servicio que no es ninguno de los
// sentinel errors de negocio.
type errNonSentinel string

func (e errNonSentinel) Error() string { return string(e) }

func postCreate(t *testing.T, svc *fakeService, body string) *httptest.ResponseRecorder {
	t.Helper()
	handler, secret, userID := authenticated(t, CreateRequestHandler(svc))
	req := withBearer(httptest.NewRequest(http.MethodPost, "/api/v1/recommendations", strings.NewReader(body)), secret, userID)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestCreateRequestHandler_ReadsOptionalParams(t *testing.T) {
	svc := &fakeService{createResult: Request{ID: uuid.New(), Status: StatusPending}}

	rec := postCreate(t, svc, `{"mood":"thrill","duration":"short","note":"sin violencia","locale":"en"}`)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("esperado 202, fue %d: %s", rec.Code, rec.Body.String())
	}
	want := RequestParams{Mood: "thrill", Duration: "short", Note: "sin violencia", Locale: "en"}
	if svc.createParams != want {
		t.Fatalf("parámetros inesperados: %+v", svc.createParams)
	}
}

func TestCreateRequestHandler_EmptyOrMissingBodyMeansNoParams(t *testing.T) {
	for name, body := range map[string]string{"sin body": "", "solo espacios": "  \n", "objeto vacío": "{}"} {
		svc := &fakeService{createResult: Request{ID: uuid.New(), Status: StatusPending}}

		rec := postCreate(t, svc, body)

		if rec.Code != http.StatusAccepted || svc.createParams != (RequestParams{}) {
			t.Errorf("%s: esperado 202 sin parámetros, fue %d con %+v", name, rec.Code, svc.createParams)
		}
	}
}

func TestCreateRequestHandler_MalformedBodiesAreRejectedBeforeReachingTheService(t *testing.T) {
	cases := map[string]string{
		"no es JSON":        `no es json`,
		"campo desconocido": `{"mood":"happy","user_id":"otro"}`,
		"tipo incorrecto":   `{"mood":42}`,
		"body enorme":       `{"note":"` + strings.Repeat("a", maxCreateBodyBytes) + `"}`,
	}
	for name, body := range cases {
		svc := &fakeService{createResult: Request{ID: uuid.New()}}

		rec := postCreate(t, svc, body)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: esperado 400, fue %d", name, rec.Code)
		}
		if svc.createParams != (RequestParams{}) {
			t.Errorf("%s: un body inválido no debe llegar al servicio", name)
		}
	}
}

func TestCreateRequestHandler_InvalidParams_Maps400WithReason(t *testing.T) {
	svc := &fakeService{createErr: invalidParams("ánimo no soportado")}

	rec := postCreate(t, svc, `{"mood":"x"}`)

	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "ánimo no soportado") {
		t.Fatalf("esperado 400 con el motivo, fue %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGetRequestHandler_LanguageParam_IsForwardedAndValidated(t *testing.T) {
	svc := &fakeService{getResult: RequestView{Request: Request{Status: StatusCompleted}, Recommendation: &Recommendation{Title: "The Matrix", Language: "es", Reasoning: "Motivo."}}}
	handler, secret, userID := authenticated(t, GetRequestHandler(svc))

	do := func(query string) *httptest.ResponseRecorder {
		id := uuid.NewString()
		req := withBearer(httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/"+id+query, nil), secret, userID)
		req.SetPathValue("request_id", id)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := do("?language=en"); rec.Code != http.StatusOK || svc.localizeLanguage != "en" ||
		!strings.Contains(rec.Body.String(), `"reasoning_language":"es"`) || !strings.Contains(rec.Body.String(), `"translation_status":"READY"`) {
		t.Fatalf("respuesta inesperada: %d %s (idioma=%q)", rec.Code, rec.Body.String(), svc.localizeLanguage)
	}
	if rec := do("?language=fr"); rec.Code != http.StatusBadRequest {
		t.Fatalf("idioma inválido: se esperaba 400, fue %d", rec.Code)
	}
}

func TestRequestResponse_IncludesTheCriteriaOfTheRequest(t *testing.T) {
	view := RequestView{Request: Request{Status: StatusCompleted, Params: RequestParams{Mood: "scare", Duration: "short", Note: "algo corto", Locale: "en"}}}

	body, err := json.Marshal(toRequestResponse(view))
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if !strings.Contains(string(body), `"params":{"mood":"scare","duration":"short","note":"algo corto","locale":"en"}`) {
		t.Fatalf("la respuesta debe incluir los criterios de la solicitud: %s", body)
	}
}
