package recommendations

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/google/uuid"

	"backend/internal/interests"
	"backend/internal/likes"
	"backend/internal/movies"
	"backend/internal/profile"
	"backend/internal/watched"
)

// claimTimeout es cuánto bloquea cada ciclo esperando un trabajo antes de
// volver a chequear si el contexto se canceló. La cancelación del
// contexto no interrumpe un BLMOVE ya bloqueado (el cliente Redis no
// tiene ContextTimeoutEnabled activado): el shutdown queda acotado por
// este valor como peor caso, no es instantáneo ante SIGTERM/SIGINT.
const claimTimeout = 5 * time.Second

// infraErrorBackoff evita un hot loop si PostgreSQL está caído: cada vez
// que una operación de PostgreSQL falla por un error real de infraestructura
// (no un simple "ya estaba tomado"), se espera este tiempo antes de continuar.
const infraErrorBackoff = 2 * time.Second

const (
	// DefaultMaxAttempts es el máximo de intentos de procesamiento por request.
	DefaultMaxAttempts = 4

	// retryBackoffBase es la espera tras el primer intento fallido; se duplica
	// con cada intento posterior (2 s, 4 s, 8 s...) hasta retryBackoffMax.
	retryBackoffBase = 2 * time.Second
	retryBackoffMax  = 60 * time.Second
)

// Mensajes que se persisten en last_error y expone el GET. Son fijos y
// genéricos a propósito: el detalle técnico (errores de proveedores, cuerpos,
// causas de red) solo va a los logs, nunca a PostgreSQL.
const (
	msgNoLikes   = "Agrega al menos una película a tus favoritos para generar una recomendación."
	msgRetrying  = "No se pudo generar la recomendación en este intento; se reintentará."
	msgExhausted = "No se pudo generar la recomendación tras varios intentos."
	msgPermanent = "No se pudo generar la recomendación por un error del servicio."
)

type processorRepository interface {
	ClaimForProcessing(ctx context.Context, id uuid.UUID, maxAttempts int, exhaustedMessage string) (Request, bool, error)
	MarkRetrying(ctx context.Context, id uuid.UUID, lastError string) (bool, error)
	MarkProcessingFailed(ctx context.Context, id uuid.UUID, lastError string) (bool, error)
	Complete(ctx context.Context, id uuid.UUID, rec Recommendation) (bool, error)
}

type processorQueue interface {
	Claim(ctx context.Context, timeout time.Duration) (uuid.UUID, bool, error)
	Ack(ctx context.Context, requestID uuid.UUID) error
	Requeue(ctx context.Context, requestID uuid.UUID) error
	ReclaimAbandoned(ctx context.Context) (int, error)
}

// recommendedReader lee las películas ya recomendadas con los mismos criterios; lo
// satisface *Repository. Es opcional en ProcessorDeps.
type recommendedReader interface {
	ListRecommendedByCriteria(ctx context.Context, userID uuid.UUID, params RequestParams) ([]int, error)
}

// interestsReader lee la colección "Me interesa"; lo satisface
// *interests.Repository.
type interestsReader interface {
	ListByUser(ctx context.Context, userID uuid.UUID) ([]interests.Interest, error)
}

type likesReader interface {
	ListByUser(ctx context.Context, userID uuid.UUID) ([]likes.Like, error)
}

// watchedReader lee las vistas (con puntuación) del usuario; lo satisface
// *watched.Repository.
type watchedReader interface {
	ListByUser(ctx context.Context, userID uuid.UUID) ([]watched.Watch, error)
}

// feedbackReader lee la opinión vigente del usuario por película; lo satisface
// *Repository.
type feedbackReader interface {
	ListFeedbackByUser(ctx context.Context, userID uuid.UUID) ([]FeedbackEntry, error)
}

type suggester interface {
	Suggest(ctx context.Context, input SuggestionInput) (Suggestion, error)
}

// preferencesReader lee las preferencias del usuario (las del onboarding);
// lo satisface *profile.Repository. found=false si nunca las guardó.
type preferencesReader interface {
	GetPreferences(ctx context.Context, userID uuid.UUID) (profile.Preferences, bool, error)
}

// genreNamer traduce IDs de género de TMDB a nombres. Lo satisface
// *movies.Service, que cachea la lista en memoria.
type genreNamer interface {
	Genres(ctx context.Context, language string) ([]movies.Genre, error)
}

// Los nombres de los géneros van al prompt en el idioma de la solicitud (es o en),
// el mismo en que la API los pide a TMDB para la interfaz: así API y worker
// comparten la misma entrada de la caché de géneros y no duplican la consulta.

type suggestionResolver interface {
	Resolve(ctx context.Context, suggestion Suggestion, exclusions Exclusions, avoidedGenreIDs []int) (Recommendation, error)
}

// rateLimiter limita únicamente las llamadas a Groq (no las de TMDB).
type rateLimiter interface {
	Wait(ctx context.Context) error
}

// ProcessorDeps agrupa las dependencias del Processor.
type ProcessorDeps struct {
	Repo      processorRepository
	Queue     processorQueue
	Likes     likesReader
	Watched   watchedReader
	Interests interestsReader
	Feedback  feedbackReader
	// Recommended es opcional: sin él no se excluyen las ya recomendadas.
	Recommended recommendedReader
	Preferences preferencesReader
	Genres      genreNamer
	Suggester   suggester
	Resolver    suggestionResolver
	Limiter     rateLimiter
	// MaxAttempts es el máximo de intentos de procesamiento por request. Un
	// valor <= 0 usa DefaultMaxAttempts.
	MaxAttempts int
}

// Processor procesa de a una las solicitudes de recomendación (invariante de
// un único worker secuencial): reserva el mensaje en Redis, genera la
// recomendación con Groq + TMDB y persiste un estado terminal en PostgreSQL.
// Los reintentos ocurren en memoria, con el mensaje reservado en `processing`
// de Redis todo el tiempo; el head-of-line blocking que eso implica es una
// decisión aceptada para este alcance.
type Processor struct {
	repo        processorRepository
	queue       processorQueue
	likes       likesReader
	watched     watchedReader
	interests   interestsReader
	feedback    feedbackReader
	recommended recommendedReader
	preferences preferencesReader
	genres      genreNamer
	suggester   suggester
	resolver    suggestionResolver
	limiter     rateLimiter
	maxAttempts int

	// sleep espera d o hasta que ctx termine. Es un campo solo para que los
	// tests no esperen tiempo real; en producción es sleepContext.
	sleep func(ctx context.Context, d time.Duration) error
}

func NewProcessor(deps ProcessorDeps) *Processor {
	maxAttempts := deps.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = DefaultMaxAttempts
	}
	return &Processor{
		repo:        deps.Repo,
		queue:       deps.Queue,
		likes:       deps.Likes,
		watched:     deps.Watched,
		interests:   deps.Interests,
		feedback:    deps.Feedback,
		recommended: deps.Recommended,
		preferences: deps.Preferences,
		genres:      deps.Genres,
		suggester:   deps.Suggester,
		resolver:    deps.Resolver,
		limiter:     deps.Limiter,
		maxAttempts: maxAttempts,
		sleep:       sleepContext,
	}
}

// Run recupera primero cualquier trabajo abandonado por una corrida
// anterior de este mismo worker y después entra al loop principal hasta
// que ctx se cancele.
func (p *Processor) Run(ctx context.Context) {
	reclaimed, err := p.queue.ReclaimAbandoned(ctx)
	if err != nil {
		log.Printf("error recuperando trabajos abandonados: %v", err)
	} else if reclaimed > 0 {
		log.Printf("se recuperaron %d trabajos abandonados en processing", reclaimed)
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		// Un error causado por el propio shutdown no es una falla a reportar.
		if err := p.processOne(ctx); err != nil && ctx.Err() == nil {
			log.Printf("error procesando un trabajo: %v", err)
		}
	}
}

// processOne reserva un mensaje de Redis, lo procesa hasta un estado
// terminal (con reintentos en memoria si hace falta) y recién entonces lo
// ackea. Si process devuelve ack=false el mensaje NO se ackea: queda en
// `processing` (o vuelve a `pending`) para ser recuperado.
func (p *Processor) processOne(ctx context.Context) error {
	requestID, ok, err := p.queue.Claim(ctx, claimTimeout)
	if err != nil {
		// Redis caído (o un mensaje inválido descartado): Run reintenta de
		// inmediato, así que sin esta espera un Claim que falla al instante
		// giraría en un busy loop con spam de logs. Espera cancelable.
		_ = p.sleep(ctx, infraErrorBackoff)
		return err
	}
	if !ok {
		return nil // timeout normal del BLMOVE, no había trabajo
	}

	ack, err := p.process(ctx, requestID)
	if err != nil {
		return err
	}
	if ack {
		return p.queue.Ack(ctx, requestID)
	}
	return nil
}

// process ejecuta el ciclo de vida completo de una request. Devuelve
// ack=true solo si la request llegó a un estado terminal persistido, o si ya
// no hay nada que hacer con ella (terminal, obsoleta o inexistente). En
// cualquier otro caso (shutdown, fallo de infraestructura) devuelve
// ack=false y el mensaje no se confirma.
//
// attempts en PostgreSQL cuenta los intentos de procesamiento INICIADOS (cada
// vuelta del loop que reclama la request) y nunca supera maxAttempts: el propio
// ClaimForProcessing decide, de forma atómica, si queda un intento o si hay que
// cerrar la request como FAILED. Con maxAttempts=4 los intentos 1, 2, 3 y 4 se
// ejecutan; un fallo retryable en el cuarto pasa a FAILED sin quinta vuelta.
// Un intento interrumpido (crash, shutdown) cuenta como intento.
func (p *Processor) process(ctx context.Context, id uuid.UUID) (ack bool, err error) {
	// Títulos ya descartados en ESTA solicitud (viven solo en memoria, mientras dura
	// el procesamiento): el próximo intento le pide al modelo no repetirlos.
	var rejected []string
	for {
		req, claimed, err := p.repo.ClaimForProcessing(ctx, id, p.maxAttempts, msgExhausted)
		if err != nil {
			return p.infraFailure(ctx, id, err)
		}
		if !claimed {
			// La request no existe o ya es terminal (duplicado en la cola, o ya
			// procesada). No hay nada que hacer: se ackea, sin llamar a proveedores.
			log.Printf("request %s ya estaba en un estado terminal o no existe, se descarta el mensaje", id)
			return true, nil
		}
		if req.Status == StatusFailed {
			// Recuperación con los intentos agotados (el último intento se
			// interrumpió, o maxAttempts se redujo): el propio claim dejó la
			// request en FAILED sin incrementar attempts. El terminal ya está
			// persistido: se ackea, sin llamar a ningún proveedor.
			log.Printf("request %s recuperada con los intentos agotados (attempts=%d, max=%d): FAILED", id, req.Attempts, p.maxAttempts)
			return true, nil
		}

		liked, err := p.likes.ListByUser(ctx, req.UserID)
		if err != nil {
			return p.infraFailure(ctx, id, err)
		}
		if len(liked) == 0 {
			return p.fail(ctx, req, msgNoLikes)
		}

		// Las preferencias se leen en cada intento (son una lectura barata) y un
		// fallo de PostgreSQL es de infraestructura, igual que al leer las favoritas.
		prefs, _, err := p.preferences.GetPreferences(ctx, req.UserID)
		if err != nil {
			return p.infraFailure(ctx, id, err)
		}

		// Vistas y feedback también se leen en cada intento: si el usuario los cambia
		// mientras se reintenta, las exclusiones y señales del siguiente intento ya
		// lo reflejan.
		watchedMovies, err := p.watched.ListByUser(ctx, req.UserID)
		if err != nil {
			return p.infraFailure(ctx, id, err)
		}
		interested, err := p.interests.ListByUser(ctx, req.UserID)
		if err != nil {
			return p.infraFailure(ctx, id, err)
		}
		feedback, err := p.feedback.ListFeedbackByUser(ctx, req.UserID)
		if err != nil {
			return p.infraFailure(ctx, id, err)
		}

		var recommended []int
		if p.recommended != nil {
			recommended, err = p.recommended.ListRecommendedByCriteria(ctx, req.UserID, req.Params)
			if err != nil {
				return p.infraFailure(ctx, id, err)
			}
		}

		taste := userTaste{Liked: liked, Watched: watchedMovies, Interested: interested, Feedback: feedback, Recommended: recommended, Prefs: prefs}
		rec, failure := p.generate(ctx, req, taste, rejected)
		if failure == nil {
			return p.complete(ctx, req, rec)
		}
		// Shutdown: el ctx terminó durante el trabajo. No es un fallo de la
		// request: sin Ack, sin FAILED. Queda en PROCESSING y el reclaim del
		// arranque la retoma.
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		failure.log(id, req.Attempts)
		if failure.rejectedTitle != "" && len(rejected) < maxRejectedInPrompt {
			rejected = append(rejected, failure.rejectedTitle)
		}

		switch {
		case failure.noLikes:
			return p.fail(ctx, req, msgNoLikes)
		case !failure.retryable:
			return p.fail(ctx, req, msgPermanent)
		case req.Attempts >= p.maxAttempts:
			return p.fail(ctx, req, msgExhausted)
		}

		// Reintento en memoria: PROCESSING -> RETRYING, espera y otra vuelta
		// (que hará RETRYING -> PROCESSING con attempts+1). El mensaje sigue
		// reservado en `processing`; no se reinserta en `pending`.
		marked, err := p.repo.MarkRetrying(ctx, id, msgRetrying)
		if err != nil {
			return p.infraFailure(ctx, id, err)
		}
		if !marked {
			log.Printf("request %s ya no estaba en PROCESSING al pasar a RETRYING, se descarta el mensaje", id)
			return true, nil
		}
		// El Retry-After de Groq se respeta tal cual, sin recortarlo: la espera es
		// max(backoff exponencial, Retry-After). Puede ser larga y, con un único
		// worker, bloquea el resto de la cola (head-of-line blocking aceptado). La
		// espera es cancelable; si el proceso se reinicia el Retry-After se
		// pierde (vive solo en memoria) y el próximo intento no espera.
		wait := max(retryBackoff(req.Attempts), failure.retryAfter)
		// Solo categoría genérica y duraciones: nunca bodies, prompts, claves ni
		// el detalle del proveedor (ese, ya sin la API key, lo registra
		// failure.log). Hace visible una espera larga por Retry-After.
		log.Printf("request %s: intento %d de %d falló (%s); se reintenta en %v (backoff %v, Retry-After %v)",
			id, req.Attempts, p.maxAttempts, failure.category, wait, retryBackoff(req.Attempts), failure.retryAfter)
		if err := p.sleep(ctx, wait); err != nil {
			// Shutdown durante la espera: la request queda en RETRYING, que
			// ClaimForProcessing también acepta.
			return false, err
		}
	}
}

// userTaste reúne todo lo que se sabe del usuario en un intento: lo que se le
// cuenta a Groq (señales) y lo que el resolver excluye (por ID de TMDB).
type userTaste struct {
	Liked      []likes.Like
	Watched    []watched.Watch
	Interested []interests.Interest
	Feedback   []FeedbackEntry
	// Recommended son los ids ya recomendados con los mismos criterios que la solicitud.
	Recommended []int
	Prefs       profile.Preferences
}

// exclusions son las películas que no se pueden recomendar: favoritas, vistas y
// las que el usuario marcó "no me interesa"; además, las guardadas en "Me
// interesa" (exclusión suave: se levanta si la petición pide justo esa
// película) y lo que la petición pide evitar. note es la petición del usuario.
func (t userTaste) exclusions(note string) Exclusions {
	ex := Exclusions{Note: note, RecommendedIDs: t.Recommended}
	for _, i := range t.Interested {
		ex.InterestedIDs = append(ex.InterestedIDs, i.TMDBMovieID)
	}
	for _, l := range t.Liked {
		ex.FavoriteIDs = append(ex.FavoriteIDs, l.TMDBMovieID)
	}
	for _, w := range t.Watched {
		ex.WatchedIDs = append(ex.WatchedIDs, w.TMDBMovieID)
	}
	for _, f := range t.Feedback {
		if !f.Interested {
			ex.NotInterestedIDs = append(ex.NotInterestedIDs, f.TMDBMovieID)
		}
	}
	return ex
}

// generate ejecuta los pasos externos de un intento: espera turno del rate
// limiter, pide una Suggestion a Groq y la resuelve contra TMDB. El limiter
// va ANTES de Groq y no se aplica a TMDB.
func (p *Processor) generate(ctx context.Context, req Request, taste userTaste, rejected []string) (Recommendation, *attemptFailure) {
	input, err := p.suggestionInput(ctx, req, taste, rejected)
	if err != nil {
		return Recommendation{}, classifyAttemptError(err)
	}
	if err := p.limiter.Wait(ctx); err != nil {
		return Recommendation{}, classifyAttemptError(err)
	}
	suggestion, err := p.suggester.Suggest(ctx, input)
	if err != nil {
		return Recommendation{}, classifyAttemptError(err)
	}
	rec, err := p.resolver.Resolve(ctx, suggestion, taste.exclusions(req.Params.Note), taste.Prefs.AvoidedGenreIDs)
	if err != nil {
		failure := classifyAttemptError(err)
		if failure.category == categoryUnusableSuggestion || failure.category == categoryAvoidedGenre {
			failure.rejectedTitle = suggestion.Title
		}
		return Recommendation{}, failure
	}
	return rec, nil
}

// suggestionInput reúne lo que se le cuenta al modelo: favoritas, preferencias
// (con los géneros ya traducidos a nombres) y los parámetros de esta solicitud.
// La lista de géneros sale de la caché en memoria; si TMDB falla al pedirla, el
// error es temporal (movies.ErrUpstream) y el intento se reintenta.
func (p *Processor) suggestionInput(ctx context.Context, req Request, taste userTaste, rejected []string) (SuggestionInput, error) {
	prefs := taste.Prefs
	input := SuggestionInput{
		Liked: taste.Liked, Watched: taste.Watched, Interested: taste.Interested, Feedback: taste.Feedback,
		TasteDescription: prefs.TasteDescription, Params: req.Params, Rejected: rejected,
	}
	if len(prefs.FavoriteGenreIDs) == 0 && len(prefs.AvoidedGenreIDs) == 0 {
		return input, nil
	}

	genres, err := p.genres.Genres(ctx, req.Params.Locale) // "" usa el idioma por defecto
	if err != nil {
		return SuggestionInput{}, err
	}
	names := make(map[int]string, len(genres))
	for _, g := range genres {
		names[g.ID] = g.Name
	}
	input.FavoriteGenres = genreNames(prefs.FavoriteGenreIDs, names)
	input.AvoidedGenres = genreNames(prefs.AvoidedGenreIDs, names)
	return input, nil
}

// genreNames traduce IDs a nombres, omitiendo los IDs que TMDB ya no conoce.
func genreNames(ids []int, names map[int]string) []string {
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		if name, ok := names[id]; ok {
			result = append(result, name)
		}
	}
	return result
}

// complete persiste la recomendación y COMPLETED de forma atómica.
func (p *Processor) complete(ctx context.Context, req Request, rec Recommendation) (bool, error) {
	done, err := p.repo.Complete(ctx, req.ID, rec)
	if err != nil {
		return p.infraFailure(ctx, req.ID, err)
	}
	if !done {
		// La request ya no estaba en PROCESSING (fue eliminada o ya es
		// terminal): no hay estado que escribir ni nada más que reintentar.
		log.Printf("request %s ya no estaba en PROCESSING al completarse, se descarta el resultado", req.ID)
	}
	return true, nil
}

// fail persiste FAILED con un mensaje genérico. Solo se ackea si el estado
// terminal quedó persistido (o si ya no hay nada que persistir).
func (p *Processor) fail(ctx context.Context, req Request, message string) (bool, error) {
	failed, err := p.repo.MarkProcessingFailed(ctx, req.ID, message)
	if err != nil {
		return p.infraFailure(ctx, req.ID, err)
	}
	if !failed {
		log.Printf("request %s ya no estaba en PROCESSING al marcarse FAILED, se descarta el mensaje", req.ID)
	}
	return true, nil
}

// infraFailure resuelve un error de infraestructura de PostgreSQL. Si es por
// el shutdown, se sale sin tocar nada. Si no, el mensaje ya estaba reservado
// en `processing` y no se puede perder: se devuelve a `pending` con Requeue
// (sin Ack) y se espera un breve backoff para no generar un hot loop si la
// base sigue caída.
//
// Costo asumido: al volver a reclamarse, ClaimForProcessing incrementa
// attempts otra vez, y si el fallo ocurrió tras una respuesta de Groq esa
// llamada se repite.
func (p *Processor) infraFailure(ctx context.Context, id uuid.UUID, cause error) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if requeueErr := p.queue.Requeue(ctx, id); requeueErr != nil {
		log.Printf("error reencolando %s tras fallo de infraestructura: %v", id, requeueErr)
	}
	_ = p.sleep(ctx, infraErrorBackoff) // cancelable; el error del ctx lo maneja Run
	return false, cause
}

// retryBackoff es la espera exponencial tras el intento número `attempt`
// (1-based): 2 s, 4 s, 8 s..., acotada a retryBackoffMax.
func retryBackoff(attempt int) time.Duration {
	d := retryBackoffBase
	for i := 1; i < attempt && d < retryBackoffMax; i++ {
		d *= 2
	}
	return min(d, retryBackoffMax)
}

// Categorías de fallo de una sugerencia (aptas para logs).
const (
	categoryUnusableSuggestion = "sugerencia inutilizable"
	categoryAvoidedGenre       = "película de un género a evitar o sin géneros verificables"
)

// attemptFailure describe por qué falló un intento y cómo reaccionar.
type attemptFailure struct {
	retryable  bool
	noLikes    bool
	retryAfter time.Duration
	// rejectedTitle es el título sugerido que no sirvió (si lo hay); se le pide al
	// modelo no repetirlo en el siguiente intento.
	rejectedTitle string
	// category es una descripción genérica y segura del fallo, apta para logs.
	category string
	cause    error
}

// classifyAttemptError traduce un error de Groq, del resolver o del limiter
// a la reacción del Processor:
//
//	A) La Suggestion no sirve (salida inválida, no resuelta, ya favorita, vista o
//	   marcada "no me interesa", de un género a evitar):
//	   retryable, el próximo intento pide una NUEVA Suggestion.
//	B) Fallo temporal externo (Groq 429/498/5xx/red, TMDB temporal): retryable.
//	C) Fallo definitivo (Groq 4xx, TMDB permanente) o desconocido: FAILED.
//
// Un error que no se reconoce se trata como definitivo: reintentar a ciegas
// gastaría llamadas a proveedores por algo que no sabemos si se arregla.
func classifyAttemptError(err error) *attemptFailure {
	var providerErr *ProviderError
	switch {
	case errors.Is(err, ErrNoLikes):
		return &attemptFailure{noLikes: true, category: "sin likes utilizables", cause: err}
	case errors.As(err, &providerErr):
		category := "error definitivo del proveedor de IA"
		if providerErr.Retryable {
			category = "error temporal del proveedor de IA"
		}
		return &attemptFailure{retryable: providerErr.Retryable, retryAfter: providerErr.RetryAfter, category: category, cause: err}
	case errors.Is(err, ErrAvoidedGenre), errors.Is(err, ErrGenresUnverifiable):
		return &attemptFailure{retryable: true, category: categoryAvoidedGenre, cause: err}
	case errors.Is(err, ErrMovieNotResolved), errors.Is(err, ErrAlreadyLiked),
		errors.Is(err, ErrAlreadyWatched), errors.Is(err, ErrNotInterested),
		errors.Is(err, ErrAlreadyInterested), errors.Is(err, ErrAlreadyRecommended), errors.Is(err, ErrExcludedByNote):
		return &attemptFailure{retryable: true, category: categoryUnusableSuggestion, cause: err}
	case errors.Is(err, movies.ErrUpstreamPermanent):
		return &attemptFailure{category: "error definitivo de TMDB", cause: err}
	case errors.Is(err, movies.ErrUpstream):
		return &attemptFailure{retryable: true, category: "error temporal de TMDB", cause: err}
	default:
		return &attemptFailure{category: "error no clasificado", cause: err}
	}
}

// log registra el detalle técnico del fallo, que NUNCA se persiste. Para un
// ProviderError se incluye su Detail (ya sin la API key, ver sanitizeDetail).
func (f *attemptFailure) log(requestID uuid.UUID, attempt int) {
	var providerErr *ProviderError
	if errors.As(f.cause, &providerErr) {
		log.Printf("request %s intento %d falló: %v (status=%d retryable=%v retry_after=%v detalle=%q)",
			requestID, attempt, providerErr, providerErr.StatusCode, providerErr.Retryable, providerErr.RetryAfter, providerErr.Detail)
		return
	}
	log.Printf("request %s intento %d falló: %v (retryable=%v)", requestID, attempt, f.cause, f.retryable)
}
