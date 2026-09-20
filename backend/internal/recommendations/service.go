package recommendations

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/google/uuid"
)

// ErrEnqueueFailed indica que la solicitud se creó en PostgreSQL pero no
// se pudo encolar en Redis. La solicitud queda marcada FAILED.
var ErrEnqueueFailed = errors.New("no se pudo encolar la solicitud")

// ErrInconsistentState indica una violación de la invariante del dominio: una
// solicitud COMPLETED sin su recomendación. Complete las persiste en una sola
// transacción, así que solo podría ocurrir por corrupción o manipulación
// manual. El detalle es interno: nunca se expone al cliente.
var ErrInconsistentState = errors.New("solicitud COMPLETED sin recomendación")

// ErrNotCompleted indica que se intentó dar feedback sobre una solicitud que
// todavía no tiene recomendación (o que falló).
var ErrNotCompleted = errors.New("la solicitud no tiene una recomendación completada")

// NotEnoughFavoritesError indica que el usuario todavía no tiene las favoritas
// mínimas para solicitar una recomendación. No se crea ninguna solicitud.
type NotEnoughFavoritesError struct {
	Current  int
	Required int
}

func (e *NotEnoughFavoritesError) Error() string {
	return fmt.Sprintf("se necesitan al menos %d películas favoritas (hay %d)", e.Required, e.Current)
}

// historyLimit es el máximo de solicitudes que devuelve el historial. Es fijo y
// documentado: para este alcance no hace falta paginación.
const historyLimit = 50

type serviceRepository interface {
	Create(ctx context.Context, userID uuid.UUID, params RequestParams) (Request, error)
	MarkFailed(ctx context.Context, id uuid.UUID, lastError string) (bool, error)
	GetByIDForUser(ctx context.Context, id, userID uuid.UUID) (RequestView, error)
	ListByUser(ctx context.Context, userID uuid.UUID, limit int) ([]RequestView, error)
	SetFeedback(ctx context.Context, requestID, userID uuid.UUID, interested bool) (bool, error)
	ClearFeedback(ctx context.Context, requestID, userID uuid.UUID) error
}

type serviceQueue interface {
	Enqueue(ctx context.Context, requestID uuid.UUID) error
}

// favoritesCounter cuenta las favoritas del usuario; lo satisface likes.Service.
type favoritesCounter interface {
	Count(ctx context.Context, userID uuid.UUID) (int, error)
}

type Service struct {
	repo         serviceRepository
	queue        serviceQueue
	favorites    favoritesCounter
	minFavorites int

	// Traducción de explicaciones (opcional, ver WithTranslations).
	translations     translationStore
	translationQueue translationEnqueuer
}

func NewService(repo serviceRepository, queue serviceQueue, favorites favoritesCounter, minFavorites int) *Service {
	return &Service{repo: repo, queue: queue, favorites: favorites, minFavorites: minFavorites}
}

// WithTranslations habilita la traducción de explicaciones ya generadas (ver
// Localize). Sin ella, Localize devuelve las explicaciones en su idioma original.
func (s *Service) WithTranslations(store translationStore, queue translationEnqueuer) *Service {
	s.translations = store
	s.translationQueue = queue
	return s
}

// CreateRequest valida los parámetros, exige el mínimo de favoritas, inserta la
// solicitud (con sus parámetros) y la encola. Si el enqueue falla, la
// solicitud queda persistida como FAILED (ver diseño aprobado en §5): no
// se revierte el insert, para conservar un rastro auditable en lugar de
// dejar un request "fantasma" en PENDING que nadie va a procesar nunca.
func (s *Service) CreateRequest(ctx context.Context, userID uuid.UUID, params RequestParams) (Request, error) {
	params, err := params.normalize()
	if err != nil {
		return Request{}, err
	}
	count, err := s.favorites.Count(ctx, userID)
	if err != nil {
		return Request{}, err
	}
	if count < s.minFavorites {
		return Request{}, &NotEnoughFavoritesError{Current: count, Required: s.minFavorites}
	}

	req, err := s.repo.Create(ctx, userID, params)
	if err != nil {
		return Request{}, err
	}

	if err := s.queue.Enqueue(ctx, req.ID); err != nil {
		log.Printf("error encolando request %s: %v", req.ID, err)
		if _, markErr := s.repo.MarkFailed(ctx, req.ID, "error interno al encolar la solicitud"); markErr != nil {
			log.Printf("error marcando FAILED la request %s tras fallo de enqueue: %v", req.ID, markErr)
		}
		return req, ErrEnqueueFailed
	}

	return req, nil
}

// GetRequest devuelve la solicitud del usuario con su recomendación si está
// COMPLETED. Una solicitud COMPLETED sin recomendación viola la invariante del
// dominio: se loguea y se devuelve ErrInconsistentState (el handler responde un
// 500 genérico).
func (s *Service) GetRequest(ctx context.Context, userID, requestID uuid.UUID) (RequestView, error) {
	view, err := s.repo.GetByIDForUser(ctx, requestID, userID)
	if err != nil {
		return RequestView{}, err
	}
	if violatesInvariant(view) {
		log.Printf("inconsistencia: la solicitud %s está COMPLETED pero no tiene recomendación", view.ID)
		return RequestView{}, ErrInconsistentState
	}
	return view, nil
}

// ListRequests devuelve el historial del usuario, de la más reciente a la más
// antigua, hasta historyLimit. Una inconsistencia aislada (COMPLETED sin
// recomendación) no hace fallar la colección: el ítem se conserva con
// recommendation null y se loguea.
func (s *Service) ListRequests(ctx context.Context, userID uuid.UUID) ([]RequestView, error) {
	views, err := s.repo.ListByUser(ctx, userID, historyLimit)
	if err != nil {
		return nil, err
	}
	for _, view := range views {
		if violatesInvariant(view) {
			log.Printf("inconsistencia: la solicitud %s está COMPLETED pero no tiene recomendación", view.ID)
		}
	}
	return views, nil
}

func violatesInvariant(view RequestView) bool {
	return view.Status == StatusCompleted && view.Recommendation == nil
}

// SetFeedback registra o cambia la opinión del usuario sobre la recomendación de
// una solicitud. Solo se admite sobre una solicitud propia y COMPLETED: ajena o
// inexistente es ErrNotFound (no se distinguen) y en otro estado, ErrNotCompleted.
// No modifica la solicitud ni la recomendación: el historial queda intacto.
func (s *Service) SetFeedback(ctx context.Context, userID, requestID uuid.UUID, interested bool) error {
	if err := s.requireCompleted(ctx, userID, requestID); err != nil {
		return err
	}
	ok, err := s.repo.SetFeedback(ctx, requestID, userID, interested)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// ClearFeedback retira la opinión (idempotente). Aplica las mismas reglas de
// pertenencia y estado que SetFeedback.
func (s *Service) ClearFeedback(ctx context.Context, userID, requestID uuid.UUID) error {
	if err := s.requireCompleted(ctx, userID, requestID); err != nil {
		return err
	}
	return s.repo.ClearFeedback(ctx, requestID, userID)
}

func (s *Service) requireCompleted(ctx context.Context, userID, requestID uuid.UUID) error {
	view, err := s.repo.GetByIDForUser(ctx, requestID, userID)
	if err != nil {
		return err
	}
	if view.Status != StatusCompleted {
		return ErrNotCompleted
	}
	return nil
}

// Localize ajusta las explicaciones de las recomendaciones de views al idioma
// pedido (vacío = dejarlas como se generaron). Para cada una:
//
//   - si ya está en ese idioma, no se hace nada;
//   - si existe su traducción, se usa (no se vuelve a llamar a Groq);
//   - si no, se registra el pedido y se encola en Redis para el worker. Mientras
//     tanto la recomendación queda con TranslationStatus PENDING y Reasoning vacío,
//     para no mostrar texto en el idioma equivocado.
//
// Nunca falla la consulta por un problema de traducción: ante un error de
// infraestructura se registra y la recomendación queda PENDING (el cliente reintenta
// al consultar de nuevo).
func (s *Service) Localize(ctx context.Context, views []RequestView, language string) {
	if language == "" || s.translations == nil {
		return
	}

	var pending []*Recommendation
	var ids []uuid.UUID
	for i := range views {
		rec := views[i].Recommendation
		if rec == nil || rec.Language == language {
			continue
		}
		pending = append(pending, rec)
		ids = append(ids, rec.ID)
	}
	if len(pending) == 0 {
		return
	}

	translations, toEnqueue, err := s.translations.EnsureTranslations(ctx, ids, language)
	if err != nil {
		log.Printf("error preparando traducciones al idioma %s: %v", language, err)
		translations = nil
	}
	for _, id := range toEnqueue {
		if err := s.translationQueue.Enqueue(ctx, id, language); err != nil {
			// La fila queda PENDING: pasado translationStalePending se vuelve a encolar.
			log.Printf("error encolando la traducción de %s (%s): %v", id, language, err)
		}
	}

	for _, rec := range pending {
		t, found := translations[rec.ID]
		rec.Language = language
		switch {
		case found && t.Status == TranslationCompleted:
			rec.Reasoning = t.Reasoning
			rec.TranslationStatus = ""
		case found && t.Status == TranslationFailed:
			rec.Reasoning = ""
			rec.TranslationStatus = TranslationFailed
		default:
			rec.Reasoning = ""
			rec.TranslationStatus = TranslationPending
		}
	}
}
