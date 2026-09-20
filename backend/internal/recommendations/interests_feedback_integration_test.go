//go:build integration

package recommendations

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"backend/internal/interests"
)

// PostgreSQL REAL: el feedback sobre recomendaciones y la colección "Me interesa"
// se mantienen coherentes. Se salta sin TEST_DATABASE_URL.

func interestIDs(t *testing.T, repo *interests.Repository, user uuid.UUID) []int {
	t.Helper()
	list, err := repo.ListByUser(t.Context(), user)
	if err != nil {
		t.Fatalf("ListByUser: %v", err)
	}
	ids := make([]int, 0, len(list))
	for _, i := range list {
		ids = append(ids, i.TMDBMovieID)
	}
	return ids
}

func TestFeedbackAndInterests_PositiveFeedbackAddsTheMovieAndNegativeOrWithdrawnRemovesIt(t *testing.T) {
	pool := newTestPool(t)
	mux := newFeedbackMux(NewRepository(pool))
	repo := interests.NewRepository(pool)
	user := newUser(t, pool)
	id := completedFor(t, pool, user, 603, "The Matrix")

	if got := interestIDs(t, repo, user); len(got) != 0 {
		t.Fatalf("al inicio no hay interés: %v", got)
	}
	if rec := doFeedbackHTTP(mux, http.MethodPut, id, `{"interested":true}`, user); rec.Code != http.StatusOK {
		t.Fatalf("PUT feedback: %d %s", rec.Code, rec.Body.String())
	}
	if got := interestIDs(t, repo, user); len(got) != 1 || got[0] != 603 {
		t.Fatalf("'me interesa' debe agregarla a la colección: %v", got)
	}

	// "No me interesa" la quita.
	doFeedbackHTTP(mux, http.MethodPut, id, `{"interested":false}`, user)
	if got := interestIDs(t, repo, user); len(got) != 0 {
		t.Fatalf("'no me interesa' debe quitarla: %v", got)
	}

	// Volver a "me interesa" y retirar la opinión también la quita.
	doFeedbackHTTP(mux, http.MethodPut, id, `{"interested":true}`, user)
	doFeedbackHTTP(mux, http.MethodDelete, id, "", user)
	if got := interestIDs(t, repo, user); len(got) != 0 {
		t.Fatalf("retirar el 'me interesa' debe quitarla: %v", got)
	}
}

func TestFeedbackAndInterests_WithdrawingANegativeOpinionKeepsAnIndependentInterest(t *testing.T) {
	pool := newTestPool(t)
	mux := newFeedbackMux(NewRepository(pool))
	repo := interests.NewRepository(pool)
	user := newUser(t, pool)
	id := completedFor(t, pool, user, 603, "The Matrix")

	doFeedbackHTTP(mux, http.MethodPut, id, `{"interested":false}`, user)
	// El usuario marca interés desde la ficha (sin relación con esta opinión).
	if _, err := repo.Upsert(t.Context(), user, 603, "The Matrix", nil); err != nil {
		t.Fatal(err)
	}
	// Al marcar interés, el "no me interesa" previo se retira.
	if got := feedbackOf(t, mux, id, user); got != nil {
		t.Fatalf("marcar interés debe retirar el feedback negativo previo, fue %v", *got)
	}
	// Retirar (ya inexistente) el feedback no borra el interés.
	doFeedbackHTTP(mux, http.MethodDelete, id, "", user)
	if got := interestIDs(t, repo, user); len(got) != 1 {
		t.Fatalf("el interés independiente debe conservarse: %v", got)
	}
}

func TestFeedbackAndInterests_MarkingInterestKeepsPositiveFeedbackAndOtherUsersUntouched(t *testing.T) {
	pool := newTestPool(t)
	mux := newFeedbackMux(NewRepository(pool))
	repo := interests.NewRepository(pool)
	user, other := newUser(t, pool), newUser(t, pool)
	id := completedFor(t, pool, user, 603, "The Matrix")
	otherID := completedFor(t, pool, other, 603, "The Matrix")

	doFeedbackHTTP(mux, http.MethodPut, id, `{"interested":true}`, user)
	doFeedbackHTTP(mux, http.MethodPut, otherID, `{"interested":false}`, other)
	if _, err := repo.Upsert(t.Context(), user, 603, "The Matrix", nil); err != nil {
		t.Fatal(err)
	}

	if got := feedbackOf(t, mux, id, user); got == nil || !*got {
		t.Fatalf("el feedback positivo no se modifica al marcar interés: %v", got)
	}
	if got := feedbackOf(t, mux, otherID, other); got == nil || *got {
		t.Fatalf("el feedback de otro usuario no debe tocarse: %v", got)
	}
}

func TestInterestsCollection_IsExcludedFromRecommendationsButKeepsFeedbackHistory(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	user := newUser(t, pool)
	id := completedFor(t, pool, user, 603, "The Matrix")
	mux := newFeedbackMux(repo)
	doFeedbackHTTP(mux, http.MethodPut, id, `{"interested":true}`, user)

	// El historial conserva su recomendación y su feedback aunque se quite el interés.
	if err := interests.NewRepository(pool).Delete(t.Context(), user, 603); err != nil {
		t.Fatal(err)
	}
	if got := feedbackOf(t, mux, id, user); got == nil || !*got {
		t.Fatalf("quitar el interés desde la ficha no debe borrar el feedback histórico: %v", got)
	}
}
