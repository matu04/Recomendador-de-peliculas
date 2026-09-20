package recommendations

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("solicitud no encontrada")

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Create(ctx context.Context, userID uuid.UUID, params RequestParams) (Request, error) {
	req, err := scanRequest(r.pool.QueryRow(ctx,
		`INSERT INTO recommendation_requests (user_id, mood, duration, note, locale)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING `+requestColumns,
		userID, params.Mood, params.Duration, params.Note, params.Locale,
	))
	if err != nil {
		return Request{}, err
	}
	return req, nil
}

// MarkFailed marca como FAILED una solicitud que todavía está PENDING. Se
// usa exclusivamente para el caso "el enqueue inicial en Redis falló": la
// solicitud nunca llegó a ser tomada por un worker.
func (r *Repository) MarkFailed(ctx context.Context, id uuid.UUID, lastError string) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE recommendation_requests
		 SET status = 'FAILED'::recommendation_status, last_error = $2, updated_at = now()
		 WHERE id = $1 AND status = 'PENDING'::recommendation_status`,
		id, lastError,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// ClaimForProcessing inicia un intento de procesamiento, o cierra la request
// si ya no le quedan intentos. La decisión es UNA sola sentencia atómica en
// PostgreSQL, tomada sobre el valor de attempts que la fila tenía ANTES:
//
//   - attempts < maxAttempts: la request pasa a PROCESSING y attempts + 1.
//   - attempts >= maxAttempts: la request pasa a FAILED, attempts NO cambia y
//     last_error recibe exhaustedMessage. Devuelve ok=true con
//     Request.Status == StatusFailed: el terminal ya quedó persistido y el
//     caller no debe llamar a ningún proveedor. Esto ocurre al recuperar una
//     request cuyo último intento se interrumpió (crash, shutdown) o si
//     maxAttempts se redujo respecto de una request ya existente.
//
// Así attempts nunca supera maxAttempts por culpa de un claim: el flujo
// normal jamás reclama con attempts >= maxAttempts (ante un fallo retryable
// en el último intento pasa a FAILED en vez de reintentar), de modo que ese
// caso solo puede ser una recuperación, sin importar el estado de origen.
//
// Estados de origen aceptados:
//   - PENDING: primer intento.
//   - RETRYING: nuevo intento tras un fallo temporal.
//   - PROCESSING: recuperación tras un crash o shutdown. Un intento
//     interrumpido cuenta como intento (esto acota el reproceso de un
//     "poison pill").
//
// Las requests COMPLETED o FAILED nunca se reclaman (ok=false): es lo que
// vuelve inocuo un mensaje duplicado en la cola.
//
// IMPORTANTE: como PROCESSING es reclamable, este UPDATE no impide por sí
// solo que dos claims concurrentes sobre una request PROCESSING avancen ambos
// (aunque sí garantiza que attempts nunca pase de maxAttempts). La exclusión
// mutua descansa en el invariante de un único worker secuencial (el mismo del
// que depende ReclaimAbandoned). Con más de un worker habría que distinguir
// "en curso" de "abandonado" (por ejemplo con un timestamp de claim o un
// lease).
func (r *Repository) ClaimForProcessing(ctx context.Context, id uuid.UUID, maxAttempts int, exhaustedMessage string) (Request, bool, error) {
	if maxAttempts < 1 {
		return Request{}, false, errors.New("maxAttempts debe ser al menos 1")
	}

	// Todas las expresiones del SET se evalúan contra la fila anterior, por
	// eso "attempts >= $2" decide antes de incrementar.
	req, err := scanRequest(r.pool.QueryRow(ctx,
		`UPDATE recommendation_requests
		 SET status = CASE WHEN attempts >= $2::integer
		                   THEN 'FAILED'::recommendation_status
		                   ELSE 'PROCESSING'::recommendation_status END,
		     attempts = CASE WHEN attempts >= $2::integer THEN attempts ELSE attempts + 1 END,
		     last_error = CASE WHEN attempts >= $2::integer THEN $3::text ELSE last_error END,
		     updated_at = now()
		 WHERE id = $1 AND status IN (
		     'PENDING'::recommendation_status,
		     'RETRYING'::recommendation_status,
		     'PROCESSING'::recommendation_status
		 )
		 RETURNING `+requestColumns,
		id, maxAttempts, exhaustedMessage,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Request{}, false, nil
		}
		return Request{}, false, err
	}
	return req, true, nil
}

// MarkRetrying pasa PROCESSING -> RETRYING tras un fallo temporal del
// intento en curso. ok=false significa que la request ya no estaba en
// PROCESSING (por ejemplo, ya terminó): no se modifica nada.
func (r *Repository) MarkRetrying(ctx context.Context, id uuid.UUID, lastError string) (bool, error) {
	return r.transitionFromProcessing(ctx, id, StatusRetrying, lastError)
}

// MarkProcessingFailed pasa PROCESSING -> FAILED: error definitivo o
// intentos agotados. Es distinto de MarkFailed, que solo aplica a una
// request PENDING que nunca llegó a la cola.
func (r *Repository) MarkProcessingFailed(ctx context.Context, id uuid.UUID, lastError string) (bool, error) {
	return r.transitionFromProcessing(ctx, id, StatusFailed, lastError)
}

func (r *Repository) transitionFromProcessing(ctx context.Context, id uuid.UUID, to Status, lastError string) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE recommendation_requests
		 SET status = $2::recommendation_status, last_error = $3, updated_at = now()
		 WHERE id = $1 AND status = 'PROCESSING'::recommendation_status`,
		id, string(to), lastError,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// Complete persiste la recomendación y deja la request en COMPLETED en una
// única transacción: nunca queda una request COMPLETED sin recomendación
// ni una recomendación sin que la request esté COMPLETED.
//
// El UPDATE con guard status='PROCESSING' va primero: toma el lock de la
// fila (serializa Completes concurrentes) y decide si corresponde
// continuar. ok=false significa que la request no estaba en PROCESSING
// (ya COMPLETED, FAILED, o un intento tardío): no se inserta nada y el
// caller debe tratarlo como "nada que hacer", no como error.
//
// Si el INSERT falla (incluida una violación de UNIQUE(request_id), que
// aquí indicaría un estado inconsistente) se hace rollback y la request
// sigue en PROCESSING.
func (r *Repository) Complete(ctx context.Context, id uuid.UUID, rec Recommendation) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) // no-op si ya se hizo Commit

	tag, err := tx.Exec(ctx,
		`UPDATE recommendation_requests
		 SET status = 'COMPLETED'::recommendation_status, last_error = NULL, updated_at = now()
		 WHERE id = $1 AND status = 'PROCESSING'::recommendation_status`,
		id,
	)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO recommendations (request_id, tmdb_movie_id, title, poster_path, reasoning)
		 VALUES ($1, $2, $3, $4, $5)`,
		id, rec.TMDBMovieID, rec.Title, rec.PosterPath, rec.Reasoning,
	)
	if err != nil {
		return false, err
	}

	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// Consulta de lectura de una solicitud con su recomendación y su feedback. Es UNA
// sola sentencia con LEFT JOIN (sin N+1) y por lo tanto un único snapshot: la
// solicitud y su recomendación siempre son coherentes entre sí.
//
//   - recommendations.request_id es UNIQUE: el JOIN produce a lo sumo una fila
//     por solicitud, sin duplicados.
//   - La condición r.status = 'COMPLETED' dentro del JOIN hace que la
//     recomendación solo aparezca en COMPLETED, por construcción, aunque
//     hubiera una fila huérfana asociada a una solicitud en otro estado.
//   - El aislamiento por usuario (WHERE r.user_id) es parte de la propia
//     sentencia: nunca se filtra después en Go.
const requestViewSelect = `SELECT r.id, r.user_id, r.status, r.attempts, r.last_error, r.created_at, r.updated_at,
		rec.tmdb_movie_id, rec.title, rec.poster_path, rec.reasoning, fb.is_positive, rec.id,
		r.mood, r.duration, r.note, r.locale
	 FROM recommendation_requests r
	 LEFT JOIN recommendations rec
	        ON rec.request_id = r.id AND r.status = 'COMPLETED'::recommendation_status
	 LEFT JOIN recommendation_feedback fb ON fb.recommendation_id = rec.id`

// GetByIDForUser devuelve ErrNotFound tanto si el id no existe como si
// pertenece a otro usuario: el caller no debe poder distinguir ambos
// casos (mismo criterio ya usado en likes).
func (r *Repository) GetByIDForUser(ctx context.Context, id, userID uuid.UUID) (RequestView, error) {
	view, err := scanRequestView(r.pool.QueryRow(ctx,
		requestViewSelect+` WHERE r.id = $1 AND r.user_id = $2`,
		id, userID,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RequestView{}, ErrNotFound
		}
		return RequestView{}, err
	}
	return view, nil
}

// ListByUser devuelve las solicitudes del usuario (con su recomendación cuando
// corresponde) de la más reciente a la más antigua, hasta limit. El desempate
// por id hace el orden determinista. Nunca devuelve nil: sin solicitudes
// devuelve un slice vacío.
func (r *Repository) ListByUser(ctx context.Context, userID uuid.UUID, limit int) ([]RequestView, error) {
	if limit < 1 {
		return nil, errors.New("limit debe ser al menos 1")
	}

	rows, err := r.pool.Query(ctx,
		requestViewSelect+` WHERE r.user_id = $1 ORDER BY r.created_at DESC, r.id DESC LIMIT $2`,
		userID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	views := make([]RequestView, 0)
	for rows.Next() {
		view, err := scanRequestView(rows)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return views, nil
}

// requestColumns son las columnas que lee scanRequest (incluye los parámetros
// de la solicitud, que necesita el worker).
const requestColumns = `id, user_id, status, attempts, last_error, created_at, updated_at, mood, duration, note, locale`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRequest(row rowScanner) (Request, error) {
	var req Request
	var status string
	err := row.Scan(&req.ID, &req.UserID, &status, &req.Attempts, &req.LastError, &req.CreatedAt, &req.UpdatedAt,
		&req.Params.Mood, &req.Params.Duration, &req.Params.Note, &req.Params.Locale)
	if err != nil {
		return Request{}, err
	}
	req.Status = Status(status)
	return req, nil
}

// scanRequestView lee una fila de requestViewSelect. Las columnas de la
// recomendación llegan NULL si no hay recomendación asociada (LEFT JOIN).
func scanRequestView(row rowScanner) (RequestView, error) {
	var view RequestView
	var status string
	var movieID *int
	var title, posterPath, reasoning *string
	var recommendationID *uuid.UUID
	var params RequestParams

	err := row.Scan(
		&view.ID, &view.UserID, &status, &view.Attempts, &view.LastError, &view.CreatedAt, &view.UpdatedAt,
		&movieID, &title, &posterPath, &reasoning, &view.Feedback, &recommendationID,
		&params.Mood, &params.Duration, &params.Note, &params.Locale,
	)
	if err != nil {
		return RequestView{}, err
	}
	view.Status = Status(status)
	view.Params = params

	// tmdb_movie_id, title y reasoning son NOT NULL en la tabla: si el JOIN
	// encontró la fila, los tres vienen informados.
	if movieID != nil && title != nil && reasoning != nil && recommendationID != nil {
		view.Recommendation = &Recommendation{
			TMDBMovieID: *movieID,
			Title:       *title,
			PosterPath:  posterPath,
			Reasoning:   *reasoning,
			ID:          *recommendationID,
			Language:    params.Locale,
		}
	}
	return view, nil
}

// SetFeedback guarda o cambia la opinión del usuario sobre la recomendación de
// la solicitud. La propia sentencia exige que la solicitud sea del usuario y
// esté COMPLETED: si no lo es no inserta nada y devuelve ok=false. No toca la
// solicitud ni la recomendación.
//
// La opinión se refleja en la colección "Me interesa" (movie_interests), en la
// misma transacción: "me interesa" agrega la película (sin alterar la fecha si ya
// estaba) y "no me interesa" la quita. Así la colección y el feedback nunca se
// contradicen.
func (r *Repository) SetFeedback(ctx context.Context, requestID, userID uuid.UUID, interested bool) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // tras Commit es un no-op

	tag, err := tx.Exec(ctx,
		`INSERT INTO recommendation_feedback (recommendation_id, is_positive)
		 SELECT rec.id, $3
		 FROM recommendations rec
		 JOIN recommendation_requests r ON r.id = rec.request_id
		 WHERE r.id = $1 AND r.user_id = $2 AND r.status = 'COMPLETED'::recommendation_status
		 ON CONFLICT (recommendation_id)
		 DO UPDATE SET is_positive = EXCLUDED.is_positive, updated_at = now()`,
		requestID, userID, interested,
	)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}

	if interested {
		_, err = tx.Exec(ctx,
			`INSERT INTO movie_interests (user_id, tmdb_movie_id, title, poster_path)
			 SELECT r.user_id, rec.tmdb_movie_id, rec.title, rec.poster_path
			 FROM recommendations rec
			 JOIN recommendation_requests r ON r.id = rec.request_id
			 WHERE r.id = $1
			 ON CONFLICT (user_id, tmdb_movie_id) DO NOTHING`,
			requestID,
		)
	} else {
		_, err = tx.Exec(ctx,
			`DELETE FROM movie_interests mi
			 USING recommendations rec, recommendation_requests r
			 WHERE rec.request_id = r.id AND r.id = $1
			   AND mi.user_id = r.user_id AND mi.tmdb_movie_id = rec.tmdb_movie_id`,
			requestID,
		)
	}
	if err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// ClearFeedback retira la opinión. Idempotente: sin feedback no hace nada. Solo
// alcanza recomendaciones de solicitudes del usuario. Si la opinión retirada era
// "me interesa", la película también sale de la colección "Me interesa" (una sola
// sentencia, atómica); si era "no me interesa", la colección no se toca.
func (r *Repository) ClearFeedback(ctx context.Context, requestID, userID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`WITH removed AS (
		     DELETE FROM recommendation_feedback fb
		     USING recommendations rec, recommendation_requests r
		     WHERE fb.recommendation_id = rec.id AND rec.request_id = r.id
		       AND r.id = $1 AND r.user_id = $2
		     RETURNING fb.is_positive, rec.tmdb_movie_id, r.user_id
		 )
		 DELETE FROM movie_interests mi
		 USING removed
		 WHERE removed.is_positive
		   AND mi.user_id = removed.user_id AND mi.tmdb_movie_id = removed.tmdb_movie_id`,
		requestID, userID,
	)
	return err
}

// ListRecommendedByCriteria devuelve los ids de TMDB de las películas que ya se
// le recomendaron al usuario con exactamente el mismo ánimo, duración y nota. El
// idioma no cuenta: no es un criterio. Sirve para que repetir los mismos criterios
// proponga otra película.
func (r *Repository) ListRecommendedByCriteria(ctx context.Context, userID uuid.UUID, params RequestParams) ([]int, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT DISTINCT rec.tmdb_movie_id
		 FROM recommendations rec
		 JOIN recommendation_requests r ON r.id = rec.request_id
		 WHERE r.user_id = $1 AND r.mood = $2 AND r.duration = $3 AND r.note = $4`,
		userID, params.Mood, params.Duration, params.Note,
	)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}

// ListFeedbackByUser devuelve la opinión vigente por película (por ID de TMDB).
// Si la misma película tiene feedback en varias recomendaciones, prevalece la
// última en cambiarse: así cambiar o retirar una opinión actualiza lo que se
// excluye en el futuro.
func (r *Repository) ListFeedbackByUser(ctx context.Context, userID uuid.UUID) ([]FeedbackEntry, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT DISTINCT ON (rec.tmdb_movie_id) rec.tmdb_movie_id, rec.title, fb.is_positive
		 FROM recommendation_feedback fb
		 JOIN recommendations rec ON rec.id = fb.recommendation_id
		 JOIN recommendation_requests r ON r.id = rec.request_id
		 WHERE r.user_id = $1
		 ORDER BY rec.tmdb_movie_id, fb.updated_at DESC, fb.id DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]FeedbackEntry, 0)
	for rows.Next() {
		var e FeedbackEntry
		if err := rows.Scan(&e.TMDBMovieID, &e.Title, &e.Interested); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// EnsureTranslations devuelve la traducción vigente de cada recomendación al
// idioma pedido y deja registrada la que falta, en una sola transacción:
//
//   - sin fila: la crea PENDING;
//   - FAILED desde hace más de translationRetryAfterFailure: la vuelve a PENDING;
//   - PENDING desde hace más de translationStalePending (por ejemplo, se perdió el
//     mensaje de Redis): se marca de nuevo para reencolarla.
//
// El segundo valor son las recomendaciones que hay que encolar. Una traducción
// COMPLETED nunca se toca: se reutiliza sin volver a llamar a Groq.
func (r *Repository) EnsureTranslations(ctx context.Context, recommendationIDs []uuid.UUID, language string) (map[uuid.UUID]Translation, []uuid.UUID, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)

	now := time.Now()
	rows, err := tx.Query(ctx,
		`INSERT INTO recommendation_translations (recommendation_id, language)
		 SELECT unnest($1::uuid[]), $2::text
		 ON CONFLICT (recommendation_id, language) DO UPDATE
		     SET status = 'PENDING', updated_at = now()
		     WHERE (recommendation_translations.status = 'FAILED'
		            AND recommendation_translations.updated_at < $3)
		        OR (recommendation_translations.status = 'PENDING'
		            AND recommendation_translations.updated_at < $4)
		 RETURNING recommendation_id`,
		recommendationIDs, language,
		now.Add(-translationRetryAfterFailure), now.Add(-translationStalePending),
	)
	if err != nil {
		return nil, nil, err
	}
	toEnqueue, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, nil, err
	}

	rows, err = tx.Query(ctx,
		`SELECT recommendation_id, status, COALESCE(reasoning, '')
		 FROM recommendation_translations
		 WHERE recommendation_id = ANY($1::uuid[]) AND language = $2`,
		recommendationIDs, language,
	)
	if err != nil {
		return nil, nil, err
	}
	translations := make(map[uuid.UUID]Translation, len(recommendationIDs))
	for rows.Next() {
		var id uuid.UUID
		var status, reasoning string
		if err := rows.Scan(&id, &status, &reasoning); err != nil {
			return nil, nil, err
		}
		translations[id] = Translation{Status: TranslationStatus(status), Reasoning: reasoning}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return translations, toEnqueue, nil
}

// ClaimTranslation devuelve el texto original de una traducción PENDING. ok=false
// si ya no corresponde traducir (no existe o ya terminó: mensaje duplicado).
func (r *Repository) ClaimTranslation(ctx context.Context, recommendationID uuid.UUID, language string) (TranslationSource, bool, error) {
	var source TranslationSource
	err := r.pool.QueryRow(ctx,
		`SELECT rec.reasoning, req.locale
		 FROM recommendation_translations t
		 JOIN recommendations rec ON rec.id = t.recommendation_id
		 JOIN recommendation_requests req ON req.id = rec.request_id
		 WHERE t.recommendation_id = $1 AND t.language = $2 AND t.status = 'PENDING'`,
		recommendationID, language,
	).Scan(&source.Reasoning, &source.Language)
	if errors.Is(err, pgx.ErrNoRows) {
		return TranslationSource{}, false, nil
	}
	if err != nil {
		return TranslationSource{}, false, err
	}
	return source, true, nil
}

// CompleteTranslation guarda el texto traducido. Solo actúa sobre una traducción
// PENDING: no toca la recomendación original ni ninguna otra tabla.
func (r *Repository) CompleteTranslation(ctx context.Context, recommendationID uuid.UUID, language, reasoning string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE recommendation_translations
		 SET status = 'COMPLETED', reasoning = $3, updated_at = now()
		 WHERE recommendation_id = $1 AND language = $2 AND status = 'PENDING'`,
		recommendationID, language, reasoning,
	)
	return err
}

// FailTranslation marca FAILED una traducción PENDING (reintentos agotados o error
// definitivo). La API la reintenta pasado translationRetryAfterFailure.
func (r *Repository) FailTranslation(ctx context.Context, recommendationID uuid.UUID, language string) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE recommendation_translations
		 SET status = 'FAILED', updated_at = now()
		 WHERE recommendation_id = $1 AND language = $2 AND status = 'PENDING'`,
		recommendationID, language,
	)
	return err
}
