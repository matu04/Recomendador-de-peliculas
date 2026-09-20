//go:build integration

package recommendations

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// newCompletedRecommendation crea una solicitud COMPLETED con su recomendación (en
// español) y devuelve el id de la solicitud y el de la recomendación.
func newCompletedRecommendation(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, reasoning string) (requestID, recommendationID uuid.UUID) {
	t.Helper()
	requestID = insertRequestAt(t, pool, userID, StatusCompleted, time.Now())
	insertRecommendationFor(t, pool, requestID, 603, "The Matrix", nil, reasoning)
	if err := pool.QueryRow(context.Background(),
		`SELECT id FROM recommendations WHERE request_id = $1`, requestID).Scan(&recommendationID); err != nil {
		t.Fatalf("no se pudo leer la recomendación: %v", err)
	}
	return requestID, recommendationID
}

func TestRepository_EnsureTranslations_CreatesPendingOnceAndNeverDuplicates(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)
	_, first := newCompletedRecommendation(t, pool, userID, "Motivo uno.")
	_, second := newCompletedRecommendation(t, pool, userID, "Motivo dos.")
	ctx := context.Background()

	translations, toEnqueue, err := repo.EnsureTranslations(ctx, []uuid.UUID{first, second}, "en")
	if err != nil || len(toEnqueue) != 2 {
		t.Fatalf("debe registrar y encolar las dos: %v (a encolar=%d)", err, len(toEnqueue))
	}
	if translations[first].Status != TranslationPending || translations[second].Status != TranslationPending {
		t.Fatalf("deben quedar PENDING: %+v", translations)
	}

	// Pedirlas otra vez no las vuelve a encolar ni duplica filas.
	_, toEnqueue, err = repo.EnsureTranslations(ctx, []uuid.UUID{first, second}, "en")
	if err != nil || len(toEnqueue) != 0 {
		t.Fatalf("una traducción PENDING reciente no se vuelve a encolar: %v (a encolar=%d)", err, len(toEnqueue))
	}
	var rows int
	pool.QueryRow(ctx, `SELECT count(*) FROM recommendation_translations WHERE recommendation_id = ANY($1::uuid[])`,
		[]uuid.UUID{first, second}).Scan(&rows)
	if rows != 2 {
		t.Fatalf("debe haber exactamente una fila por recomendación e idioma, hay %d", rows)
	}
}

func TestRepository_Translation_Lifecycle_CompleteReuseAndOriginalUntouched(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)
	requestID, id := newCompletedRecommendation(t, pool, userID, "Porque te gustó.")
	ctx := context.Background()
	repo.EnsureTranslations(ctx, []uuid.UUID{id}, "en")

	source, ok, err := repo.ClaimTranslation(ctx, id, "en")
	if err != nil || !ok || source.Reasoning != "Porque te gustó." || source.Language != "es" {
		t.Fatalf("debe entregar el texto original y su idioma: %+v %v %v", source, ok, err)
	}
	if err := repo.CompleteTranslation(ctx, id, "en", "Because you liked it."); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	translations, toEnqueue, _ := repo.EnsureTranslations(ctx, []uuid.UUID{id}, "en")
	if translations[id].Status != TranslationCompleted || translations[id].Reasoning != "Because you liked it." || len(toEnqueue) != 0 {
		t.Fatalf("la traducción guardada se reutiliza sin encolar: %+v (a encolar=%d)", translations[id], len(toEnqueue))
	}
	// Un duplicado del mensaje ya no tiene nada que traducir.
	if _, ok, _ := repo.ClaimTranslation(ctx, id, "en"); ok {
		t.Fatal("una traducción COMPLETED no debe volver a reclamarse")
	}

	// La recomendación original (película, texto, solicitud) no cambia.
	view, err := repo.GetByIDForUser(ctx, requestID, userID)
	if err != nil || view.Recommendation == nil || view.Recommendation.Reasoning != "Porque te gustó." ||
		view.Recommendation.TMDBMovieID != 603 || view.Recommendation.Language != "es" || view.Status != StatusCompleted {
		t.Fatalf("el original debe quedar intacto: %+v (%v)", view.Recommendation, err)
	}
}

func TestRepository_Translation_FailedAndStaleStatesAreRetried(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	userID := newUser(t, pool)
	_, failedID := newCompletedRecommendation(t, pool, userID, "Uno.")
	_, stalePendingID := newCompletedRecommendation(t, pool, userID, "Dos.")
	ctx := context.Background()
	ids := []uuid.UUID{failedID, stalePendingID}
	repo.EnsureTranslations(ctx, ids, "en")

	repo.ClaimTranslation(ctx, failedID, "en")
	if err := repo.FailTranslation(ctx, failedID, "en"); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	// FAILED reciente: todavía no se reintenta. PENDING reciente: tampoco.
	translations, toEnqueue, _ := repo.EnsureTranslations(ctx, ids, "en")
	if translations[failedID].Status != TranslationFailed || len(toEnqueue) != 0 {
		t.Fatalf("FAILED reciente debe esperar: %+v (a encolar=%d)", translations[failedID], len(toEnqueue))
	}

	// Envejecemos ambas filas: FAILED pasa a PENDING y la PENDING vieja se reencola.
	pool.Exec(ctx, `UPDATE recommendation_translations SET updated_at = now() - interval '1 hour' WHERE recommendation_id = ANY($1::uuid[])`, ids)
	translations, toEnqueue, _ = repo.EnsureTranslations(ctx, ids, "en")
	if len(toEnqueue) != 2 || translations[failedID].Status != TranslationPending || translations[stalePendingID].Status != TranslationPending {
		t.Fatalf("FAILED vieja y PENDING vieja deben reencolarse: %+v (a encolar=%d)", translations, len(toEnqueue))
	}
}

func TestRepository_Translation_ConstraintsRejectInvalidRows(t *testing.T) {
	pool := newTestPool(t)
	userID := newUser(t, pool)
	_, id := newCompletedRecommendation(t, pool, userID, "x")
	ctx := context.Background()

	for name, query := range map[string]string{
		"idioma no soportado": `INSERT INTO recommendation_translations (recommendation_id, language) VALUES ($1, 'fr')`,
		"COMPLETED sin texto": `INSERT INTO recommendation_translations (recommendation_id, language, status) VALUES ($1, 'en', 'COMPLETED')`,
		"PENDING con texto":   `INSERT INTO recommendation_translations (recommendation_id, language, status, reasoning) VALUES ($1, 'en', 'PENDING', 'x')`,
	} {
		if _, err := pool.Exec(ctx, query, id); err == nil {
			t.Errorf("%s: la base debería rechazarlo", name)
		}
	}
}

func TestTranslationQueue_EnqueueClaimRoundtrip(t *testing.T) {
	_, client, keys := newTestRedisQueue(t)
	q := &TranslationQueue{client: client, key: keys.prefix + ":translations"}
	t.Cleanup(func() { client.Del(context.Background(), q.key) })
	ctx := context.Background()
	id := uuid.New()

	if _, _, ok, err := q.Claim(ctx, time.Second); err != nil || ok {
		t.Fatalf("cola vacía: ok=%v err=%v", ok, err)
	}
	if err := q.Enqueue(ctx, id, "en"); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	gotID, language, ok, err := q.Claim(ctx, time.Second)
	if err != nil || !ok || gotID != id || language != "en" {
		t.Fatalf("trabajo inesperado: %v %q %v %v", gotID, language, ok, err)
	}

	client.RPush(ctx, q.key, "basura")
	if _, _, ok, err := q.Claim(ctx, time.Second); err == nil || ok {
		t.Fatalf("un mensaje inválido debe descartarse con error, no procesarse (ok=%v err=%v)", ok, err)
	}
}

func TestRepository_ViewIncludesCriteria_AndRecommendedByCriteriaIsPerUserAndPerCriteria(t *testing.T) {
	pool := newTestPool(t)
	repo := NewRepository(pool)
	owner, other := newUser(t, pool), newUser(t, pool)
	ctx := context.Background()

	insert := func(user uuid.UUID, params RequestParams, movieID int) uuid.UUID {
		req, err := repo.Create(ctx, user, params)
		if err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
		pool.Exec(ctx, `UPDATE recommendation_requests SET status = 'COMPLETED' WHERE id = $1`, req.ID)
		insertRecommendationFor(t, pool, req.ID, movieID, "Película", nil, "motivo")
		return req.ID
	}
	criteria := RequestParams{Mood: "scare", Duration: "short", Note: "algo corto", Locale: "es"}
	first := insert(owner, criteria, 100)
	insert(owner, RequestParams{Mood: "scare", Duration: "short", Note: "algo corto", Locale: "en"}, 101) // otro idioma: mismos criterios
	insert(owner, RequestParams{Mood: "laugh", Duration: "short", Note: "algo corto", Locale: "es"}, 102) // otro ánimo
	insert(other, criteria, 103)                                                                          // otro usuario

	view, err := repo.GetByIDForUser(ctx, first, owner)
	if err != nil || view.Params != criteria {
		t.Fatalf("la vista debe traer los criterios de SU solicitud: %+v (%v)", view.Params, err)
	}
	if _, err := repo.GetByIDForUser(ctx, first, other); err != ErrNotFound {
		t.Fatalf("otro usuario no puede leer los criterios ajenos: %v", err)
	}

	ids, err := repo.ListRecommendedByCriteria(ctx, owner, criteria)
	if err != nil || len(ids) != 2 {
		t.Fatalf("solo las del mismo usuario y criterios (idioma aparte): %v (%v)", ids, err)
	}
	for _, id := range ids {
		if id != 100 && id != 101 {
			t.Fatalf("id inesperado %d en %v", id, ids)
		}
	}
}
