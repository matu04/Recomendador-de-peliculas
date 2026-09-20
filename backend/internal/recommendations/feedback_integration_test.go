//go:build integration

package recommendations

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/auth"
)

// PostgreSQL REAL: feedback binario sobre recomendaciones, con las mismas rutas
// que cmd/api/main.go. Se salta sin TEST_DATABASE_URL.

func newFeedbackMux(repo *Repository) *http.ServeMux {
	svc := NewService(repo, &fakeQueue{}, enoughFavorites(), 5)
	requireAuth := auth.RequireAuth(httpTestSecret)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/recommendations", requireAuth(ListRequestsHandler(svc)))
	mux.Handle("GET /api/v1/recommendations/{request_id}", requireAuth(GetRequestHandler(svc)))
	mux.Handle("PUT /api/v1/recommendations/{request_id}/feedback", requireAuth(SetFeedbackHandler(svc)))
	mux.Handle("DELETE /api/v1/recommendations/{request_id}/feedback", requireAuth(ClearFeedbackHandler(svc)))
	return mux
}

func doFeedbackHTTP(mux *http.ServeMux, method string, requestID uuid.UUID, body string, user uuid.UUID) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/recommendations/"+requestID.String()+"/feedback", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+mustToken(user))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func mustToken(user uuid.UUID) string {
	token, _, err := auth.GenerateToken(user, httpTestSecret, time.Hour)
	if err != nil {
		panic(err)
	}
	return token
}

// completedFor crea una solicitud COMPLETED del usuario con su recomendación.
func completedFor(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, movieID int, title string) uuid.UUID {
	t.Helper()
	id := insertRequestAt(t, pool, user, StatusCompleted, time.Now())
	insertRecommendationFor(t, pool, id, movieID, title, nil, "motivo")
	return id
}

func feedbackOf(t *testing.T, mux *http.ServeMux, id, user uuid.UUID) *bool {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/recommendations/"+id.String(), nil)
	req.Header.Set("Authorization", "Bearer "+mustToken(user))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body.String())
	}
	return decode[requestResponse](t, rec).Feedback
}

func TestFeedbackHTTP_SetChangeAndWithdraw(t *testing.T) {
	pool := newTestPool(t)
	mux := newFeedbackMux(NewRepository(pool))
	user := newUser(t, pool)
	id := completedFor(t, pool, user, 603, "The Matrix")

	if got := feedbackOf(t, mux, id, user); got != nil {
		t.Fatalf("sin opinión debe ser null, fue %v", *got)
	}
	steps := []struct {
		method, body string
		want         *bool
	}{
		{"PUT", `{"interested":true}`, boolPtr(true)},
		{"PUT", `{"interested":false}`, boolPtr(false)}, // cambia de opinión
		{"PUT", `{"interested":false}`, boolPtr(false)}, // repetirlo es idempotente
		{"DELETE", ``, nil},                             // la retira
		{"DELETE", ``, nil},                             // retirarla otra vez no falla
	}
	for i, s := range steps {
		rec := doFeedbackHTTP(mux, s.method, id, s.body, user)
		if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
			t.Fatalf("paso %d: %d %s", i, rec.Code, rec.Body.String())
		}
		got := feedbackOf(t, mux, id, user)
		if (got == nil) != (s.want == nil) || (got != nil && *got != *s.want) {
			t.Fatalf("paso %d: feedback esperado %v, fue %v", i, s.want, got)
		}
	}
	var rows int
	pool.QueryRow(t.Context(), `SELECT count(*) FROM recommendation_feedback fb JOIN recommendations r ON r.id = fb.recommendation_id WHERE r.request_id = $1`, id).Scan(&rows)
	if rows != 0 {
		t.Fatalf("retirar el feedback debe borrar su fila, quedan %d", rows)
	}
}

func boolPtr(v bool) *bool { return &v }

func TestFeedbackHTTP_ChangingFeedback_LeavesHistoryIntact(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newFeedbackMux(repo)
	user := newUser(t, pool)
	id := completedFor(t, pool, user, 603, "The Matrix")
	other := completedFor(t, pool, user, 11, "Star Wars")

	snapshot := func() []RequestView {
		views, err := repo.ListByUser(t.Context(), user, 50)
		if err != nil {
			t.Fatal(err)
		}
		for i := range views {
			views[i].Feedback = nil // el feedback es lo único que puede cambiar
		}
		return views
	}
	before := snapshot()

	for _, s := range []struct{ method, body string }{
		{"PUT", `{"interested":true}`}, {"PUT", `{"interested":false}`}, {"DELETE", ``}, {"PUT", `{"interested":true}`},
	} {
		doFeedbackHTTP(mux, s.method, id, s.body, user)
	}

	after := snapshot()
	if len(after) != len(before) || len(after) != 2 {
		t.Fatalf("el historial no debe ganar ni perder solicitudes: antes=%d después=%d", len(before), len(after))
	}
	for i := range before {
		b, a := before[i], after[i]
		if b.ID != a.ID || b.Status != a.Status || b.Attempts != a.Attempts || !b.UpdatedAt.Equal(a.UpdatedAt) ||
			b.Recommendation == nil || a.Recommendation == nil || *b.Recommendation != *a.Recommendation {
			t.Fatalf("el historial cambió al modificar el feedback:\nantes  %+v\ndespués %+v", b, a)
		}
	}
	if feedbackOf(t, mux, other, user) != nil {
		t.Fatalf("el feedback de una solicitud no debe afectar a otra")
	}
}

func TestFeedbackHTTP_OtherUserCannotReadOrModifyFeedback(t *testing.T) {
	pool := newTestPool(t)
	mux := newFeedbackMux(NewRepository(pool))
	owner, intruder := newUser(t, pool), newUser(t, pool)
	id := completedFor(t, pool, owner, 603, "The Matrix")
	if rec := doFeedbackHTTP(mux, "PUT", id, `{"interested":true}`, owner); rec.Code != http.StatusOK {
		t.Fatalf("PUT del dueño: %d", rec.Code)
	}

	for _, s := range []struct{ method, body string }{{"PUT", `{"interested":false}`}, {"DELETE", ``}} {
		if rec := doFeedbackHTTP(mux, s.method, id, s.body, intruder); rec.Code != http.StatusNotFound {
			t.Errorf("%s ajeno: esperado 404 (indistinguible de inexistente), fue %d", s.method, rec.Code)
		}
	}
	if got := feedbackOf(t, mux, id, owner); got == nil || !*got {
		t.Fatalf("el feedback del dueño no debe cambiar: %v", got)
	}
}

func TestFeedbackHTTP_OnlyCompletedRequests(t *testing.T) {
	pool := newTestPool(t)
	mux := newFeedbackMux(NewRepository(pool))
	user := newUser(t, pool)

	for _, status := range []Status{StatusPending, StatusProcessing, StatusRetrying, StatusFailed} {
		id := insertRequestAt(t, pool, user, status, time.Now())
		for _, s := range []struct{ method, body string }{{"PUT", `{"interested":true}`}, {"DELETE", ``}} {
			if rec := doFeedbackHTTP(mux, s.method, id, s.body, user); rec.Code != http.StatusConflict {
				t.Errorf("%s en %s: esperado 409, fue %d", s.method, status, rec.Code)
			}
		}
	}
	if rec := doFeedbackHTTP(mux, "PUT", uuid.New(), `{"interested":true}`, user); rec.Code != http.StatusNotFound {
		t.Errorf("solicitud inexistente: esperado 404, fue %d", rec.Code)
	}
	var rows int
	pool.QueryRow(t.Context(), `SELECT count(*) FROM recommendation_feedback fb JOIN recommendations r ON r.id = fb.recommendation_id JOIN recommendation_requests q ON q.id = r.request_id WHERE q.user_id = $1`, user).Scan(&rows)
	if rows != 0 {
		t.Fatalf("no debe persistirse feedback en solicitudes no completadas: %d", rows)
	}
}

func TestListFeedbackByUser_ChangeOrWithdrawUpdatesFutureExclusions(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newFeedbackMux(repo)
	user := newUser(t, pool)
	id := completedFor(t, pool, user, 603, "The Matrix")

	notInterested := func() []int {
		entries, err := repo.ListFeedbackByUser(t.Context(), user)
		if err != nil {
			t.Fatal(err)
		}
		return userTaste{Feedback: entries}.exclusions("").NotInterestedIDs
	}

	if got := notInterested(); len(got) != 0 {
		t.Fatalf("sin feedback no se excluye nada: %v", got)
	}
	doFeedbackHTTP(mux, "PUT", id, `{"interested":false}`, user)
	if got := notInterested(); len(got) != 1 || got[0] != 603 {
		t.Fatalf("'no me interesa' debe excluir el 603 por ID: %v", got)
	}
	doFeedbackHTTP(mux, "PUT", id, `{"interested":true}`, user)
	if got := notInterested(); len(got) != 0 {
		t.Fatalf("cambiar a 'me interesa' deja de excluir: %v", got)
	}
	entries, _ := repo.ListFeedbackByUser(t.Context(), user)
	if len(entries) != 1 || !entries[0].Interested || entries[0].Title != "The Matrix" {
		t.Fatalf("'me interesa' es una señal positiva: %+v", entries)
	}
	doFeedbackHTTP(mux, "PUT", id, `{"interested":false}`, user)
	doFeedbackHTTP(mux, "DELETE", id, ``, user)
	if got := notInterested(); len(got) != 0 {
		t.Fatalf("retirar el feedback deja de excluir: %v", got)
	}
	if entries, _ := repo.ListFeedbackByUser(t.Context(), user); len(entries) != 0 {
		t.Fatalf("sin feedback no hay señales: %+v", entries)
	}
}

func TestListFeedbackByUser_SameMovieInTwoRequests_LatestChangeWins(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newFeedbackMux(repo)
	user := newUser(t, pool)
	first := completedFor(t, pool, user, 603, "The Matrix")
	second := completedFor(t, pool, user, 603, "The Matrix")

	doFeedbackHTTP(mux, "PUT", first, `{"interested":false}`, user)
	time.Sleep(5 * time.Millisecond)
	doFeedbackHTTP(mux, "PUT", second, `{"interested":true}`, user)

	entries, err := repo.ListFeedbackByUser(t.Context(), user)
	if err != nil || len(entries) != 1 || !entries[0].Interested {
		t.Fatalf("una entrada por película y prevalece el último cambio: %+v, %v", entries, err)
	}
	time.Sleep(5 * time.Millisecond)
	doFeedbackHTTP(mux, "PUT", first, `{"interested":false}`, user) // ahora la última es "no me interesa"
	entries, _ = repo.ListFeedbackByUser(t.Context(), user)
	if len(entries) != 1 || entries[0].Interested {
		t.Fatalf("el último cambio debe prevalecer: %+v", entries)
	}
}

func TestListFeedbackByUser_OnlyOwnFeedback(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	mux := newFeedbackMux(repo)
	a, b := newUser(t, pool), newUser(t, pool)
	doFeedbackHTTP(mux, "PUT", completedFor(t, pool, a, 603, "The Matrix"), `{"interested":false}`, a)

	if entries, _ := repo.ListFeedbackByUser(t.Context(), b); len(entries) != 0 {
		t.Fatalf("el feedback de otro usuario no debe filtrarse: %+v", entries)
	}
}

func TestFeedbackHTTP_ListIncludesFeedbackPerItem(t *testing.T) {
	pool := newTestPool(t)
	mux := newFeedbackMux(NewRepository(pool))
	user := newUser(t, pool)
	id := completedFor(t, pool, user, 603, "The Matrix")
	doFeedbackHTTP(mux, "PUT", id, `{"interested":false}`, user)

	rec := doGet(mux, "/api/v1/recommendations", mustToken(user))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"feedback":false`) {
		t.Fatalf("el historial debe incluir el feedback: %d %s", rec.Code, rec.Body.String())
	}
}
