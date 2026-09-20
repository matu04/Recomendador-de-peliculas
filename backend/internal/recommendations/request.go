package recommendations

import (
	"time"

	"github.com/google/uuid"
)

// Status refleja el enum recommendation_status de PostgreSQL, que es la
// fuente de verdad de las transiciones válidas.
type Status string

const (
	StatusPending    Status = "PENDING"
	StatusProcessing Status = "PROCESSING"
	StatusRetrying   Status = "RETRYING"
	StatusCompleted  Status = "COMPLETED"
	StatusFailed     Status = "FAILED"
)

type Request struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Status    Status
	Attempts  int
	LastError *string
	CreatedAt time.Time
	UpdatedAt time.Time
	// Params son los parámetros con que se pidió. Solo se cargan al crear y al
	// reclamar la solicitud (los necesita el worker); las vistas no los leen.
	Params RequestParams
}

// Recommendation es el resultado final de una request: snapshot mínimo de
// la película (mismo criterio que en likes) más la justificación. PosterPath
// es nullable porque TMDB no siempre tiene poster.
type Recommendation struct {
	TMDBMovieID int
	Title       string
	PosterPath  *string
	Reasoning   string

	// Los siguientes campos los completa el repositorio al leer, no el worker al
	// crear. ID identifica la fila; Language es el idioma de Reasoning (al leer, el
	// de la solicitud; tras Localize, el pedido). TranslationStatus es "" salvo que
	// se haya pedido otro idioma y su traducción aún no esté lista (Reasoning queda
	// vacío en ese caso: nunca se muestra texto en el idioma equivocado).
	ID                uuid.UUID
	Language          string
	TranslationStatus TranslationStatus
}

// RequestView es lo que se expone al consultar una solicitud: la solicitud y,
// solo si está COMPLETED, su recomendación persistida. Recommendation es nil
// para cualquier otro estado.
type RequestView struct {
	Request
	Recommendation *Recommendation
	// Feedback es la opinión del usuario sobre la recomendación: true "me
	// interesa", false "no me interesa", nil sin opinión (o sin recomendación).
	Feedback *bool
}

// FeedbackEntry es la opinión vigente del usuario sobre una película que se le
// recomendó, identificada por su ID de TMDB.
type FeedbackEntry struct {
	TMDBMovieID int
	Title       string
	Interested  bool
}
