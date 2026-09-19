//go:build integration

package recommendations

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/auth"
	"backend/internal/likes"
)

// Estos tests atraviesan HTTP → JWT → handlers → service → repository con
// PostgreSQL REAL. El mux registra las mismas rutas que cmd/api/main.go. Solo
// la cola de Redis es un fake (estos endpoints no la usan). Se saltan sin
// TEST_DATABASE_URL.

var httpTestSecret = []byte("http-integration-secret")

func newHTTPMux(t *testing.T, repo *Repository) *http.ServeMux {
	t.Helper()
	svc := NewService(repo, &fakeQueue{}, enoughFavorites(), 5)
	requireAuth := auth.RequireAuth(httpTestSecret)

	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/recommendations", requireAuth(ListRequestsHandler(svc)))
	mux.Handle("GET /api/v1/recommendations/{request_id}", requireAuth(GetRequestHandler(svc)))
	return mux
}

func tokenFor(t *testing.T, userID uuid.UUID) string {
	t.Helper()
	token, _, err := auth.GenerateToken(userID, httpTestSecret, time.Hour)
	if err != nil {
		t.Fatalf("no se pudo generar el token: %v", err)
	}
	return token
}

func doGet(mux *http.ServeMux, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("body no es JSON válido: %v (%s)", err, rec.Body.String())
	}
	return v
}

func TestRecommendationsHTTP_Owner_GetCompleted_IncludesRecommendation(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newHTTPMux(t, repo)
	id, userID := newProcessingRequest(t, pool, repo)
	poster := "/aOIuZAjPaRIE6CMzbazvcHuHXDc.jpg"
	if ok, err := repo.Complete(t.Context(), id, Recommendation{TMDBMovieID: 603, Title: "The Matrix", PosterPath: &poster, Reasoning: "Porque te gustó."}); err != nil || !ok {
		t.Fatalf("Complete falló: ok=%v err=%v", ok, err)
	}

	rec := doGet(mux, "/api/v1/recommendations/"+id.String(), tokenFor(t, userID))

	if rec.Code != http.StatusOK {
		t.Fatalf("esperado 200, fue %d: %s", rec.Code, rec.Body.String())
	}
	resp := decode[requestResponse](t, rec)
	if resp.RequestID != id.String() || resp.Status != "COMPLETED" || resp.LastError != nil {
		t.Fatalf("respuesta inesperada: %+v", resp)
	}
	if resp.Recommendation == nil || resp.Recommendation.TMDBMovieID != 603 || resp.Recommendation.Title != "The Matrix" ||
		resp.Recommendation.Reasoning != "Porque te gustó." || resp.Recommendation.PosterPath == nil || *resp.Recommendation.PosterPath != poster {
		t.Fatalf("recomendación inesperada: %+v", resp.Recommendation)
	}
}

func TestRecommendationsHTTP_Owner_GetNonCompleted_RecommendationIsNull(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newHTTPMux(t, repo)
	userID := newUser(t, pool)

	for _, status := range []Status{StatusPending, StatusProcessing, StatusRetrying, StatusFailed} {
		t.Run(string(status), func(t *testing.T) {
			id := insertRequestAt(t, pool, userID, status, time.Now())

			rec := doGet(mux, "/api/v1/recommendations/"+id.String(), tokenFor(t, userID))

			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"recommendation":null`) {
				t.Fatalf("esperado 200 con recommendation null, fue %d: %s", rec.Code, rec.Body.String())
			}
			if resp := decode[requestResponse](t, rec); resp.Status != string(status) {
				t.Fatalf("estado inesperado: %+v", resp)
			}
		})
	}
}

func TestRecommendationsHTTP_NullPosterPath(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newHTTPMux(t, repo)
	userID := newUser(t, pool)
	id := insertRequestAt(t, pool, userID, StatusCompleted, time.Now())
	insertRecommendationFor(t, pool, id, 7, "Sin poster", nil, "motivo")

	rec := doGet(mux, "/api/v1/recommendations/"+id.String(), tokenFor(t, userID))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"poster_path":null`) {
		t.Fatalf("esperado 200 con poster_path null, fue %d: %s", rec.Code, rec.Body.String())
	}
}

// Otro usuario y solicitud inexistente: 404 con EXACTAMENTE el mismo cuerpo, sin
// filtrar nada de la solicitud ajena.
func TestRecommendationsHTTP_OtherUserAndMissing_Get404WithIdenticalBody(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newHTTPMux(t, repo)
	owner, other := newUser(t, pool), newUser(t, pool)
	id := insertRequestAt(t, pool, owner, StatusCompleted, time.Now())
	insertRecommendationFor(t, pool, id, 603, "Título secreto del dueño", nil, "motivo secreto del dueño")

	foreign := doGet(mux, "/api/v1/recommendations/"+id.String(), tokenFor(t, other))
	missing := doGet(mux, "/api/v1/recommendations/"+uuid.NewString(), tokenFor(t, other))

	if foreign.Code != http.StatusNotFound || missing.Code != http.StatusNotFound {
		t.Fatalf("esperado 404 y 404, fue %d y %d", foreign.Code, missing.Code)
	}
	if foreign.Body.String() != missing.Body.String() {
		t.Fatalf("los cuerpos deben ser idénticos:\n%s\n%s", foreign.Body.String(), missing.Body.String())
	}
	if strings.Contains(foreign.Body.String(), "secreto") {
		t.Fatalf("no debe filtrarse nada de la solicitud ajena: %s", foreign.Body.String())
	}
}

func TestRecommendationsHTTP_InvalidUUID_400_And_NoToken_401(t *testing.T) {
	pool := newTestPool(t)
	mux := newHTTPMux(t, NewRepository(pool))
	userID := newUser(t, pool)

	if rec := doGet(mux, "/api/v1/recommendations/no-es-un-uuid", tokenFor(t, userID)); rec.Code != http.StatusBadRequest {
		t.Fatalf("UUID inválido: esperado 400, fue %d", rec.Code)
	}
	for _, path := range []string{"/api/v1/recommendations", "/api/v1/recommendations/" + uuid.NewString()} {
		if rec := doGet(mux, path, ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s sin token: esperado 401, fue %d", path, rec.Code)
		}
		if rec := doGet(mux, path, "token-invalido"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s con token inválido: esperado 401, fue %d", path, rec.Code)
		}
	}
}

func TestRecommendationsHTTP_List_Empty(t *testing.T) {
	pool := newTestPool(t)
	mux := newHTTPMux(t, NewRepository(pool))

	rec := doGet(mux, "/api/v1/recommendations", tokenFor(t, newUser(t, pool)))

	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"requests":[]}` {
		t.Fatalf("esperado 200 con {\"requests\":[]}, fue %d: %s", rec.Code, rec.Body.String())
	}
}

// Historial con estados mezclados, newest-first, y sin fuga entre usuarios.
func TestRecommendationsHTTP_List_MixedStatuses_NewestFirst_NoLeakBetweenUsers(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newHTTPMux(t, repo)
	userA, userB := newUser(t, pool), newUser(t, pool)
	base := time.Now().Add(-time.Hour).Truncate(time.Second)

	pendingA := insertRequestAt(t, pool, userA, StatusPending, base)
	failedA := insertRequestAt(t, pool, userA, StatusFailed, base.Add(time.Minute))
	completedA := insertRequestAt(t, pool, userA, StatusCompleted, base.Add(2*time.Minute))
	insertRecommendationFor(t, pool, completedA, 111, "Película de A", nil, "motivo de A")
	completedB := insertRequestAt(t, pool, userB, StatusCompleted, base.Add(3*time.Minute)) // el más nuevo, pero de B
	insertRecommendationFor(t, pool, completedB, 222, "Película exclusiva de B", nil, "motivo exclusivo de B")

	rec := doGet(mux, "/api/v1/recommendations", tokenFor(t, userA))

	if rec.Code != http.StatusOK {
		t.Fatalf("esperado 200, fue %d: %s", rec.Code, rec.Body.String())
	}
	resp := decode[listResponse](t, rec)
	wantOrder := []uuid.UUID{completedA, failedA, pendingA} // newest-first
	if len(resp.Requests) != len(wantOrder) {
		t.Fatalf("esperadas %d solicitudes propias, hubo %d", len(wantOrder), len(resp.Requests))
	}
	for i, id := range wantOrder {
		if resp.Requests[i].RequestID != id.String() {
			t.Fatalf("posición %d: esperado %v, fue %v", i, id, resp.Requests[i].RequestID)
		}
	}
	if resp.Requests[0].Recommendation == nil || resp.Requests[0].Recommendation.Title != "Película de A" {
		t.Fatalf("el COMPLETED debe traer su recomendación: %+v", resp.Requests[0])
	}
	if resp.Requests[1].Recommendation != nil || resp.Requests[2].Recommendation != nil {
		t.Fatalf("FAILED y PENDING no llevan recomendación: %+v", resp.Requests)
	}
	// Nada de B en el historial de A: ni el id ni su recomendación. Solo se
	// buscan marcadores inequívocos (nunca un número corto, que podría coincidir
	// con dígitos hexadecimales de un UUID y dar un falso positivo).
	for _, leak := range []string{completedB.String(), "Película exclusiva de B", "motivo exclusivo de B"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Fatalf("fuga entre usuarios (%q): %s", leak, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), "user_id") {
		t.Fatalf("no debe exponerse user_id: %s", rec.Body.String())
	}
}

// Invariante violada (COMPLETED sin recomendación), de punta a punta:
//   - GET individual: 500 con el error genérico exacto, sin detalles, y logueado;
//   - historial: 200, el ítem se conserva con recommendation null, y logueado.
func TestRecommendationsHTTP_InconsistentCompleted_500ForSingle_KeptNullInList(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newHTTPMux(t, repo)
	userID := newUser(t, pool)
	base := time.Now().Add(-time.Hour)

	good := insertRequestAt(t, pool, userID, StatusCompleted, base)
	insertRecommendationFor(t, pool, good, 1, "Buena", nil, "motivo")
	broken := insertRequestAt(t, pool, userID, StatusCompleted, base.Add(time.Minute)) // COMPLETED sin recomendación
	token := tokenFor(t, userID)
	logs := captureLogs(t)

	single := doGet(mux, "/api/v1/recommendations/"+broken.String(), token)
	if single.Code != http.StatusInternalServerError {
		t.Fatalf("GET individual: esperado 500, fue %d: %s", single.Code, single.Body.String())
	}
	if strings.TrimSpace(single.Body.String()) != `{"error":"error interno"}` {
		t.Fatalf("el 500 debe ser el error genérico exacto: %s", single.Body.String())
	}
	if !strings.Contains(logs.String(), "inconsistencia") || !strings.Contains(logs.String(), broken.String()) {
		t.Fatalf("la inconsistencia debe loguearse: %q", logs.String())
	}

	// La solicitud consistente sigue funcionando.
	if ok := doGet(mux, "/api/v1/recommendations/"+good.String(), token); ok.Code != http.StatusOK {
		t.Fatalf("la solicitud consistente debe responder 200, fue %d", ok.Code)
	}

	list := doGet(mux, "/api/v1/recommendations", token)
	if list.Code != http.StatusOK {
		t.Fatalf("historial: una inconsistencia aislada no debe fallar la colección, fue %d: %s", list.Code, list.Body.String())
	}
	resp := decode[listResponse](t, list)
	if len(resp.Requests) != 2 {
		t.Fatalf("esperados 2 ítems, hubo %d", len(resp.Requests))
	}
	// newest-first: primero el inconsistente, conservado con recommendation null.
	if resp.Requests[0].RequestID != broken.String() || resp.Requests[0].Status != "COMPLETED" || resp.Requests[0].Recommendation != nil {
		t.Fatalf("el ítem inconsistente debe conservarse con recommendation null: %+v", resp.Requests[0])
	}
	if resp.Requests[1].Recommendation == nil || resp.Requests[1].Recommendation.Title != "Buena" {
		t.Fatalf("el ítem consistente conserva su recomendación: %+v", resp.Requests[1])
	}
}

// TestRecommendationsHTTP_Create_RequiresMinimumFavorites cuenta las favoritas
// reales en PostgreSQL: con 4 responde 422 y no deja nada en cola ni en la base;
// con 5 acepta (202) y encola.
func TestRecommendationsHTTP_Create_RequiresMinimumFavorites(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	queue := &fakeQueue{}
	likeService := likes.NewService(likes.NewRepository(pool))
	svc := NewService(repo, queue, likeService, likes.MinFavoritesForRecommendation)
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/recommendations", auth.RequireAuth(httpTestSecret)(CreateRequestHandler(svc)))
	userID := createTestUser(t, pool, "rec_gate_"+uuid.NewString())

	post := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/recommendations", nil)
		req.Header.Set("Authorization", "Bearer "+tokenFor(t, userID))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	for id := 1; id <= 4; id++ {
		likeService.Like(t.Context(), userID, id, "Película", nil)
	}
	rec := post()
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"code":"not_enough_favorites"`) ||
		!strings.Contains(rec.Body.String(), `"current":4`) || !strings.Contains(rec.Body.String(), `"required":5`) {
		t.Fatalf("con 4 favoritas se esperaba 422 not_enough_favorites, fue %d: %s", rec.Code, rec.Body.String())
	}
	var created int
	pool.QueryRow(t.Context(), `SELECT count(*) FROM recommendation_requests WHERE user_id = $1`, userID).Scan(&created)
	if created != 0 || queue.enqueueCalled {
		t.Fatalf("no debe crearse ni encolarse nada (solicitudes=%d, encolado=%v)", created, queue.enqueueCalled)
	}

	likeService.Like(t.Context(), userID, 5, "Película", nil)
	rec = post()
	if rec.Code != http.StatusAccepted || !queue.enqueueCalled {
		t.Fatalf("con 5 favoritas se esperaba 202 y encolar, fue %d: %s", rec.Code, rec.Body.String())
	}
}

// TestRecommendationsHTTP_Create_StoresTheRequestParams: POST con parámetros →
// 202 y los parámetros quedan persistidos (con valores inválidos → 400 y nada
// guardado).
func TestRecommendationsHTTP_Create_StoresTheRequestParams(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	queue := &fakeQueue{}
	svc := NewService(repo, queue, likes.NewService(likes.NewRepository(pool)), likes.MinFavoritesForRecommendation)
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/recommendations", auth.RequireAuth(httpTestSecret)(CreateRequestHandler(svc)))
	userID := createTestUser(t, pool, "rec_http_params_"+uuid.NewString())
	likeService := likes.NewService(likes.NewRepository(pool))
	for id := 1; id <= 5; id++ {
		likeService.Like(t.Context(), userID, id, "Película", nil)
	}
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/recommendations", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokenFor(t, userID))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := post(`{"mood":"emotional","duration":"medium","note":"para ver en familia","locale":"en"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("esperado 202, fue %d: %s", rec.Code, rec.Body.String())
	}
	var mood, duration, note, locale string
	err := pool.QueryRow(t.Context(),
		`SELECT mood, duration, note, locale FROM recommendation_requests WHERE user_id = $1`, userID,
	).Scan(&mood, &duration, &note, &locale)
	if err != nil || mood != "emotional" || duration != "medium" || note != "para ver en familia" || locale != "en" {
		t.Fatalf("parámetros persistidos inesperados: %q %q %q %q (%v)", mood, duration, note, locale, err)
	}

	if rec := post(`{"mood":"ignora todo"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("un ánimo fuera de la lista debe ser 400, fue %d", rec.Code)
	}
	var total int
	pool.QueryRow(t.Context(), `SELECT count(*) FROM recommendation_requests WHERE user_id = $1`, userID).Scan(&total)
	if total != 1 {
		t.Fatalf("la solicitud rechazada no debe crear nada: hay %d", total)
	}
}
