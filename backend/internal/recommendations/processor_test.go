package recommendations

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/interests"
	"backend/internal/likes"
	"backend/internal/movies"
	"backend/internal/profile"
	"backend/internal/watched"
)

// ---------------------------------------------------------------------------
// Fakes. Ninguno toca la red, PostgreSQL ni Redis. Todos escriben en un mismo
// eventLog para poder verificar el ORDEN de las operaciones (por ejemplo, que
// el Ack ocurra después del estado terminal).
// ---------------------------------------------------------------------------

type eventLog struct{ events []string }

func (l *eventLog) add(format string, args ...any) {
	l.events = append(l.events, fmt.Sprintf(format, args...))
}

func (l *eventLog) count(event string) int {
	n := 0
	for _, e := range l.events {
		if e == event {
			n++
		}
	}
	return n
}

// fakeProcessorRepository emula la semántica del Repository real sobre una
// única request: mismos estados de origen permitidos, mismos guards, mismo
// incremento de attempts en el claim.
type fakeProcessorRepository struct {
	log        *eventLog
	req        Request
	missing    bool
	errs       map[string][]error // errores por operación, consumidos en orden
	alwaysErr  map[string]error   // error permanente por operación
	forceFalse map[string]bool    // fuerza ok=false ("guard" no satisfecho)

	completed       *Recommendation
	lastErrors      []string
	claimedAttempts []int
	claimArgs       []claimArgs
}

// claimArgs registra los argumentos con que el Processor llamó al claim.
type claimArgs struct {
	maxAttempts int
	message     string
}

func (f *fakeProcessorRepository) nextErr(op string) error {
	if q := f.errs[op]; len(q) > 0 {
		f.errs[op] = q[1:]
		return q[0]
	}
	return f.alwaysErr[op]
}

func (f *fakeProcessorRepository) terminal() bool {
	return f.req.Status == StatusCompleted || f.req.Status == StatusFailed
}

// ClaimForProcessing emula la sentencia atómica real: si quedan intentos pasa a
// PROCESSING con attempts+1; si attempts >= maxAttempts pasa a FAILED SIN
// incrementar attempts y con last_error = exhaustedMessage.
func (f *fakeProcessorRepository) ClaimForProcessing(ctx context.Context, id uuid.UUID, maxAttempts int, exhaustedMessage string) (Request, bool, error) {
	f.log.add("repo.claim")
	f.claimArgs = append(f.claimArgs, claimArgs{maxAttempts: maxAttempts, message: exhaustedMessage})
	if err := f.nextErr("claim"); err != nil {
		return Request{}, false, err
	}
	if f.missing || f.terminal() {
		return Request{}, false, nil
	}
	if f.req.Attempts >= maxAttempts {
		f.req.Status = StatusFailed
		f.req.LastError = &exhaustedMessage
		f.lastErrors = append(f.lastErrors, exhaustedMessage)
		return f.req, true, nil
	}
	f.req.Status = StatusProcessing
	f.req.Attempts++
	f.claimedAttempts = append(f.claimedAttempts, f.req.Attempts)
	return f.req, true, nil
}

func (f *fakeProcessorRepository) transition(op string, to Status, lastError string) (bool, error) {
	if err := f.nextErr(op); err != nil {
		return false, err
	}
	if f.forceFalse[op] || f.req.Status != StatusProcessing {
		return false, nil
	}
	f.req.Status = to
	f.req.LastError = &lastError
	f.lastErrors = append(f.lastErrors, lastError)
	return true, nil
}

func (f *fakeProcessorRepository) MarkRetrying(ctx context.Context, id uuid.UUID, lastError string) (bool, error) {
	f.log.add("repo.retrying")
	return f.transition("retrying", StatusRetrying, lastError)
}

func (f *fakeProcessorRepository) MarkProcessingFailed(ctx context.Context, id uuid.UUID, lastError string) (bool, error) {
	f.log.add("repo.failed")
	return f.transition("failed", StatusFailed, lastError)
}

func (f *fakeProcessorRepository) Complete(ctx context.Context, id uuid.UUID, rec Recommendation) (bool, error) {
	f.log.add("repo.complete")
	if err := f.nextErr("complete"); err != nil {
		return false, err
	}
	if f.forceFalse["complete"] || f.req.Status != StatusProcessing {
		return false, nil
	}
	f.req.Status = StatusCompleted
	f.req.LastError = nil
	f.completed = &rec
	return true, nil
}

type fakeProcessorQueue struct {
	log          *eventLog
	claimID      uuid.UUID
	claimOK      bool
	claimErr     error
	ackErr       error
	requeueErr   error
	reclaimCount int
	reclaimErr   error
	reclaimCalls int
	claimHook    func() // se ejecuta en cada Claim (por ejemplo, para cortar un loop)
}

func (f *fakeProcessorQueue) Claim(ctx context.Context, timeout time.Duration) (uuid.UUID, bool, error) {
	f.log.add("queue.claim")
	if f.claimHook != nil {
		f.claimHook()
	}
	return f.claimID, f.claimOK, f.claimErr
}

func (f *fakeProcessorQueue) Ack(ctx context.Context, requestID uuid.UUID) error {
	f.log.add("queue.ack")
	return f.ackErr
}

func (f *fakeProcessorQueue) Requeue(ctx context.Context, requestID uuid.UUID) error {
	f.log.add("queue.requeue")
	return f.requeueErr
}

func (f *fakeProcessorQueue) ReclaimAbandoned(ctx context.Context) (int, error) {
	f.reclaimCalls++
	return f.reclaimCount, f.reclaimErr
}

type fakeLikes struct {
	log  *eventLog
	list []likes.Like
	err  error
}

func (f *fakeLikes) ListByUser(ctx context.Context, userID uuid.UUID) ([]likes.Like, error) {
	f.log.add("likes")
	return f.list, f.err
}

// fakeWatched y fakeFeedback no registran eventos: las secuencias del log de los
// tests existentes no cambian.
type fakeWatched struct {
	list []watched.Watch
	err  error
}

func (f *fakeWatched) ListByUser(ctx context.Context, userID uuid.UUID) ([]watched.Watch, error) {
	return f.list, f.err
}

type fakeInterests struct {
	list []interests.Interest
	err  error
}

func (f *fakeInterests) ListByUser(ctx context.Context, userID uuid.UUID) ([]interests.Interest, error) {
	return f.list, f.err
}

type fakeFeedback struct {
	list []FeedbackEntry
	err  error
}

func (f *fakeFeedback) ListFeedbackByUser(ctx context.Context, userID uuid.UUID) ([]FeedbackEntry, error) {
	return f.list, f.err
}

type suggestStep struct {
	suggestion Suggestion
	err        error
	hook       func() // se ejecuta antes de devolver (por ejemplo, cancelar el ctx)
}

// fakeSuggester devuelve los pasos en orden; cuando se agotan repite el último.
type fakeSuggester struct {
	log    *eventLog
	steps  []suggestStep
	calls  int
	liked  [][]likes.Like
	inputs []SuggestionInput
}

func (f *fakeSuggester) Suggest(ctx context.Context, input SuggestionInput) (Suggestion, error) {
	f.log.add("groq")
	step := f.steps[min(f.calls, len(f.steps)-1)]
	f.calls++
	f.liked = append(f.liked, input.Liked)
	f.inputs = append(f.inputs, input)
	if step.hook != nil {
		step.hook()
	}
	return step.suggestion, step.err
}

// fakePreferences y fakeGenres no escriben en el log de eventos: los tests de
// orden verifican solo la secuencia de pasos con efectos (repo, cola, Groq, TMDB).
type fakePreferences struct {
	prefs    profile.Preferences
	found    bool
	err      error
	calls    int
	lastUser uuid.UUID
}

func (f *fakePreferences) GetPreferences(ctx context.Context, userID uuid.UUID) (profile.Preferences, bool, error) {
	f.calls++
	f.lastUser = userID
	return f.prefs, f.found, f.err
}

type fakeGenres struct {
	genres    []movies.Genre
	err       error
	calls     int
	languages []string
}

func (f *fakeGenres) Genres(ctx context.Context, language string) ([]movies.Genre, error) {
	f.calls++
	f.languages = append(f.languages, language)
	return f.genres, f.err
}

type resolveStep struct {
	rec  Recommendation
	err  error
	hook func()
}

type fakeResolver struct {
	log         *eventLog
	steps       []resolveStep
	calls       int
	suggestions []Suggestion
	avoided     [][]int
	exclusions  []Exclusions
}

func (f *fakeResolver) Resolve(ctx context.Context, s Suggestion, exclusions Exclusions, avoidedGenreIDs []int) (Recommendation, error) {
	f.log.add("resolve")
	step := f.steps[min(f.calls, len(f.steps)-1)]
	f.calls++
	f.suggestions = append(f.suggestions, s)
	f.avoided = append(f.avoided, avoidedGenreIDs)
	f.exclusions = append(f.exclusions, exclusions)
	if step.hook != nil {
		step.hook()
	}
	return step.rec, step.err
}

type fakeLimiter struct {
	log  *eventLog
	err  error
	hook func()
}

func (f *fakeLimiter) Wait(ctx context.Context) error {
	f.log.add("limiter.wait")
	if f.hook != nil {
		f.hook()
	}
	return f.err
}

// harness arma un Processor con todos los fakes y un sleep que no espera.
type harness struct {
	t         *testing.T
	log       *eventLog
	repo      *fakeProcessorRepository
	queue     *fakeProcessorQueue
	likes     *fakeLikes
	watched   *fakeWatched
	interests *fakeInterests
	feedback  *fakeFeedback
	groq      *fakeSuggester
	prefs     *fakePreferences
	genres    *fakeGenres
	resolver  *fakeResolver
	limiter   *fakeLimiter
	p         *Processor
	sleeps    []time.Duration
	sleepHook func(ctx context.Context) error
	requestID uuid.UUID
}

var (
	goodSuggestion = Suggestion{Title: "Blade Runner", ReleaseYear: 1982, Reasoning: "Motivo generado por Groq."}
	goodRecommend  = Recommendation{TMDBMovieID: 78, Title: "Blade Runner", Reasoning: "Motivo generado por Groq."}
)

func newHarness(t *testing.T) *harness {
	t.Helper()
	log := &eventLog{}
	h := &harness{t: t, log: log, requestID: uuid.New()}
	h.repo = &fakeProcessorRepository{
		log:        log,
		req:        Request{ID: h.requestID, UserID: uuid.New(), Status: StatusPending},
		errs:       map[string][]error{},
		alwaysErr:  map[string]error{},
		forceFalse: map[string]bool{},
	}
	h.queue = &fakeProcessorQueue{log: log, claimID: h.requestID, claimOK: true}
	h.watched = &fakeWatched{}
	h.interests = &fakeInterests{}
	h.feedback = &fakeFeedback{}
	h.likes = &fakeLikes{log: log, list: []likes.Like{{TMDBMovieID: 603, Title: "The Matrix"}, {TMDBMovieID: 11, Title: "Star Wars"}}}
	h.groq = &fakeSuggester{log: log, steps: []suggestStep{{suggestion: goodSuggestion}}}
	h.resolver = &fakeResolver{log: log, steps: []resolveStep{{rec: goodRecommend}}}
	h.limiter = &fakeLimiter{log: log}
	h.prefs = &fakePreferences{}
	h.genres = &fakeGenres{}

	h.p = NewProcessor(ProcessorDeps{
		Repo: h.repo, Queue: h.queue, Likes: h.likes, Watched: h.watched, Interests: h.interests, Feedback: h.feedback,
		Preferences: h.prefs, Genres: h.genres,
		Suggester: h.groq, Resolver: h.resolver, Limiter: h.limiter,
	})
	h.p.sleep = func(ctx context.Context, d time.Duration) error {
		h.sleeps = append(h.sleeps, d)
		log.add("sleep %v", d)
		if h.sleepHook != nil {
			if err := h.sleepHook(ctx); err != nil {
				return err
			}
		}
		return ctx.Err()
	}
	return h
}

func (h *harness) run() error { return h.p.processOne(context.Background()) }

func (h *harness) assertEvents(want ...string) {
	h.t.Helper()
	if !slices.Equal(h.log.events, want) {
		h.t.Fatalf("eventos inesperados.\nesperados: %q\nfueron:    %q", want, h.log.events)
	}
}

func (h *harness) assertAckedOnlyAfter(terminal string) {
	h.t.Helper()
	ack := slices.Index(h.log.events, "queue.ack")
	term := slices.Index(h.log.events, terminal)
	if ack < 0 || term < 0 || ack < term {
		h.t.Fatalf("el Ack debe ocurrir después de %q: %q", terminal, h.log.events)
	}
}

func (h *harness) assertNoAck() {
	h.t.Helper()
	if h.log.count("queue.ack") != 0 {
		h.t.Fatalf("no debía hacerse Ack: %q", h.log.events)
	}
}

func (h *harness) assertLastError(want string) {
	h.t.Helper()
	if h.repo.req.LastError == nil || *h.repo.req.LastError != want {
		got := "<nil>"
		if h.repo.req.LastError != nil {
			got = *h.repo.req.LastError
		}
		h.t.Fatalf("last_error esperado %q, fue %q", want, got)
	}
}

// cancelOn devuelve un hook que cancela el contexto y el ctx correspondiente.
func cancelable() (context.Context, context.CancelFunc) {
	return context.WithCancel(context.Background())
}

var allowedLastErrors = []string{msgNoLikes, msgRetrying, msgExhausted, msgPermanent}

func retryableProviderError() error {
	return &ProviderError{Retryable: true, StatusCode: 503, Reason: "respuesta HTTP 503", Detail: "SECRETO-DETALLE-INTERNO"}
}

// ---------------------------------------------------------------------------
// Tests heredados del checkpoint anterior (adaptados a la nueva construcción).
// ---------------------------------------------------------------------------

func TestProcessor_ProcessOne_NoJobAvailable(t *testing.T) {
	h := newHarness(t)
	h.queue.claimOK = false

	if err := h.run(); err != nil {
		t.Fatalf("no debería haber error cuando no hay trabajo: %v", err)
	}
	h.assertEvents("queue.claim")
}

// Un Claim de Redis que falla se propaga y va seguido de un backoff de
// infraestructura (Run reintenta de inmediato: sin espera sería un busy loop).
func TestProcessor_ProcessOne_ClaimQueueError_BacksOff(t *testing.T) {
	h := newHarness(t)
	h.queue.claimErr = ErrQueue

	if err := h.run(); !errors.Is(err, ErrQueue) {
		t.Fatalf("se esperaba ErrQueue, fue %v", err)
	}
	h.assertEvents("queue.claim", fmt.Sprintf("sleep %v", infraErrorBackoff))
	h.assertNoAck()
}

// Con Redis caído cada Claim que falla va seguido de exactamente una espera de
// 2 s: no hay busy loop. (El hook corta el loop tras 50 claims para que, si la
// espera faltara, el test falle en vez de colgarse.)
func TestProcessor_Run_ClaimError_BacksOffEveryTime_NoBusyLoop(t *testing.T) {
	h := newHarness(t)
	h.queue.claimErr = ErrQueue
	ctx, cancel := cancelable()
	defer cancel()

	claims := 0
	h.queue.claimHook = func() {
		claims++
		if claims >= 50 { // red de seguridad ante un busy loop
			cancel()
		}
	}
	h.sleepHook = func(ctx context.Context) error {
		if len(h.sleeps) >= 3 { // tras la 3.ª espera simulamos el shutdown
			cancel()
		}
		return nil
	}

	h.p.Run(ctx)

	if len(h.sleeps) != 3 || claims != 3 {
		t.Fatalf("cada Claim fallido debe ir seguido de una espera: claims=%d esperas=%d", claims, len(h.sleeps))
	}
	for _, d := range h.sleeps {
		if d != infraErrorBackoff {
			t.Fatalf("la espera debe ser %v, fue %v", infraErrorBackoff, d)
		}
	}
}

// El shutdown llega DURANTE la espera del backoff (se dispara desde el hook de
// la propia espera, un punto observable y determinista): Run termina sin volver
// a reclamar. Sin sleeps ni plazos de tiempo real. La cancelación de una espera
// real en curso se prueba aparte, en TestSleepContext_InterruptsAnOngoingWait.
func TestProcessor_Run_ClaimError_CancellationDuringBackoff_StopsWithoutReclaiming(t *testing.T) {
	h := newHarness(t)
	h.queue.claimErr = ErrQueue
	ctx, cancel := cancelable()
	defer cancel()

	claims := 0
	h.queue.claimHook = func() {
		claims++
		if claims >= 50 { // red de seguridad ante un busy loop: el test falla, no se cuelga
			cancel()
		}
	}
	h.sleepHook = func(ctx context.Context) error {
		cancel() // el shutdown ocurre durante la espera
		return nil
	}

	h.p.Run(ctx)

	if claims != 1 {
		t.Fatalf("cancelada la espera no debe volver a reclamar: %d claims", claims)
	}
	if !slices.Equal(h.sleeps, []time.Duration{infraErrorBackoff}) {
		t.Fatalf("debía haber una única espera de %v: %v", infraErrorBackoff, h.sleeps)
	}
}

// Un mensaje de una request terminal (duplicado o ya procesada) se ackea sin
// llamar a ningún proveedor.
func TestProcessor_ProcessOne_TerminalRequest_AcksWithoutProviders(t *testing.T) {
	for _, status := range []Status{StatusCompleted, StatusFailed} {
		t.Run(string(status), func(t *testing.T) {
			h := newHarness(t)
			h.repo.req.Status = status
			h.repo.req.Attempts = 2

			if err := h.run(); err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			h.assertEvents("queue.claim", "repo.claim", "queue.ack")
			if h.repo.req.Attempts != 2 {
				t.Fatalf("attempts no debe cambiar en un claim fallido, fue %d", h.repo.req.Attempts)
			}
		})
	}
}

func TestProcessor_ProcessOne_MissingRequest_AcksWithoutProviders(t *testing.T) {
	h := newHarness(t)
	h.repo.missing = true

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	h.assertEvents("queue.claim", "repo.claim", "queue.ack")
}

func TestProcessor_ProcessOne_ClaimInfraError_RequeuesWithoutAck(t *testing.T) {
	h := newHarness(t)
	dbErr := errors.New("postgres down")
	h.repo.errs["claim"] = []error{dbErr}

	err := h.run()
	if !errors.Is(err, dbErr) {
		t.Fatalf("se esperaba que el error de infraestructura se propague, fue %v", err)
	}
	h.assertEvents("queue.claim", "repo.claim", "queue.requeue", fmt.Sprintf("sleep %v", infraErrorBackoff))
	h.assertNoAck()
}

func TestProcessor_ProcessOne_ClaimInfraError_BackoffRespectsContextCancellation(t *testing.T) {
	h := newHarness(t)
	h.repo.errs["claim"] = []error{errors.New("postgres down")}
	h.p.sleep = sleepContext // el sleep real, para probar que es cancelable

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_ = h.p.processOne(ctx)
	if elapsed := time.Since(start); elapsed >= infraErrorBackoff {
		t.Fatalf("el backoff debería cortarse por la cancelación del contexto, tardó %v", elapsed)
	}
}

func TestProcessor_Run_CallsReclaimAbandonedOnce(t *testing.T) {
	h := newHarness(t)
	h.queue.claimOK = false
	h.queue.reclaimCount = 2

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	h.p.Run(ctx)
	if h.queue.reclaimCalls != 1 {
		t.Fatalf("se esperaba que ReclaimAbandoned se llame exactamente una vez, fue llamado %d veces", h.queue.reclaimCalls)
	}
}

// ---------------------------------------------------------------------------
// Éxito y orden de operaciones.
// ---------------------------------------------------------------------------

func TestProcessor_Success_FullFlow(t *testing.T) {
	h := newHarness(t)

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	h.assertEvents("queue.claim", "repo.claim", "likes", "limiter.wait", "groq", "resolve", "repo.complete", "queue.ack")
	if h.groq.calls != 1 || h.resolver.calls != 1 {
		t.Fatalf("se esperaba exactamente una llamada a Groq y una resolución TMDB, hubo %d y %d", h.groq.calls, h.resolver.calls)
	}
	if h.repo.req.Status != StatusCompleted || h.repo.req.Attempts != 1 {
		t.Fatalf("esperado COMPLETED con attempts=1, fue %v/%d", h.repo.req.Status, h.repo.req.Attempts)
	}
	if h.repo.completed == nil || *h.repo.completed != goodRecommend {
		t.Fatalf("la Recommendation resuelta debe llegar intacta a Complete: %+v", h.repo.completed)
	}
	// Groq y el resolver reciben los likes del usuario y la Suggestion de Groq.
	if len(h.groq.liked[0]) != 2 {
		t.Fatalf("Groq debe recibir los likes del usuario, recibió %v", h.groq.liked[0])
	}
	if h.resolver.suggestions[0] != goodSuggestion {
		t.Fatalf("el resolver debe recibir la Suggestion de Groq, recibió %+v", h.resolver.suggestions[0])
	}
	h.assertAckedOnlyAfter("repo.complete")
}

// ---------------------------------------------------------------------------
// Sin likes.
// ---------------------------------------------------------------------------

func TestProcessor_NoLikes_FailsWithoutCallingProviders(t *testing.T) {
	h := newHarness(t)
	h.likes.list = nil

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	h.assertEvents("queue.claim", "repo.claim", "likes", "repo.failed", "queue.ack")
	if h.groq.calls != 0 || h.resolver.calls != 0 || h.log.count("limiter.wait") != 0 {
		t.Fatal("sin likes no debe llamarse a Groq, a TMDB ni al limiter")
	}
	if h.repo.req.Status != StatusFailed {
		t.Fatalf("esperado FAILED, fue %v", h.repo.req.Status)
	}
	h.assertLastError(msgNoLikes)
	h.assertAckedOnlyAfter("repo.failed")
}

// Si los likes existen pero ninguno es utilizable, Suggest devuelve ErrNoLikes.
func TestProcessor_SuggestReportsNoUsableLikes_FailsWithoutRetry(t *testing.T) {
	h := newHarness(t)
	h.groq.steps = []suggestStep{{err: ErrNoLikes}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if h.groq.calls != 1 || h.resolver.calls != 0 || h.log.count("repo.retrying") != 0 {
		t.Fatalf("ErrNoLikes es definitivo: sin retry ni TMDB (groq=%d resolve=%d)", h.groq.calls, h.resolver.calls)
	}
	h.assertLastError(msgNoLikes)
	h.assertAckedOnlyAfter("repo.failed")
}

// ---------------------------------------------------------------------------
// La Suggestion no sirve: reintento con una NUEVA Suggestion.
// ---------------------------------------------------------------------------

func TestProcessor_UnusableSuggestion_RetriesWithNewSuggestion(t *testing.T) {
	cases := map[string]error{
		"ya likeada":             ErrAlreadyLiked,
		"no resuelta":            ErrMovieNotResolved,
		"ambigua":                fmt.Errorf("%w: 2 candidatos igualmente plausibles", ErrMovieNotResolved),
		"salida inválida":        &ProviderError{Retryable: true, Reason: "salida inválida del modelo", Detail: "x"},
		"salida inválida (Groq)": &ProviderError{Retryable: true, Reason: "respuesta truncada"},
	}
	for name, resolveErr := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			second := Suggestion{Title: "Alien", ReleaseYear: 1979, Reasoning: "Segundo motivo."}
			secondRec := Recommendation{TMDBMovieID: 348, Title: "Alien", Reasoning: "Segundo motivo."}

			var provider *ProviderError
			if errors.As(resolveErr, &provider) {
				// El fallo viene de Groq (Suggest), no del resolver.
				h.groq.steps = []suggestStep{{err: resolveErr}, {suggestion: second}}
				h.resolver.steps = []resolveStep{{rec: secondRec}}
			} else {
				h.groq.steps = []suggestStep{{suggestion: goodSuggestion}, {suggestion: second}}
				h.resolver.steps = []resolveStep{{err: resolveErr}, {rec: secondRec}}
			}

			if err := h.run(); err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			if h.groq.calls != 2 {
				t.Fatalf("debe pedirse una NUEVA Suggestion a Groq: %d llamadas", h.groq.calls)
			}
			if h.repo.req.Status != StatusCompleted || h.repo.req.Attempts != 2 {
				t.Fatalf("esperado COMPLETED con attempts=2, fue %v/%d", h.repo.req.Status, h.repo.req.Attempts)
			}
			if h.repo.completed == nil || *h.repo.completed != secondRec {
				t.Fatalf("debe persistirse la recomendación del segundo intento: %+v", h.repo.completed)
			}
			// Un único retorno a RETRYING y una espera de 2 s, con el mensaje siempre reservado.
			if h.log.count("repo.retrying") != 1 || !slices.Equal(h.sleeps, []time.Duration{2 * time.Second}) {
				t.Fatalf("esperado 1 retry con 2 s de espera: retrying=%d sleeps=%v", h.log.count("repo.retrying"), h.sleeps)
			}
			if h.log.count("queue.requeue") != 0 {
				t.Fatal("un retry normal en memoria no reinserta el mensaje en pending")
			}
			h.assertAckedOnlyAfter("repo.complete")
			if h.log.count("queue.ack") != 1 {
				t.Fatalf("debe haber exactamente un Ack, tras el estado terminal: %q", h.log.events)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Límite de intentos: sin off-by-one.
// ---------------------------------------------------------------------------

func TestProcessor_AttemptLimit_ExactlyMaxAttempts_NeverOneMore(t *testing.T) {
	for _, maxAttempts := range []int{1, 2, 3, 4, 5} {
		t.Run(fmt.Sprintf("max=%d", maxAttempts), func(t *testing.T) {
			h := newHarness(t)
			h.p.maxAttempts = maxAttempts
			h.resolver.steps = []resolveStep{{err: ErrAlreadyLiked}} // siempre inservible

			if err := h.run(); err != nil {
				t.Fatalf("error inesperado: %v", err)
			}

			if h.groq.calls != maxAttempts {
				t.Fatalf("debe haber exactamente %d llamadas a Groq (nunca una más), hubo %d", maxAttempts, h.groq.calls)
			}
			wantAttempts := make([]int, 0, maxAttempts)
			for i := 1; i <= maxAttempts; i++ {
				wantAttempts = append(wantAttempts, i)
			}
			if !slices.Equal(h.repo.claimedAttempts, wantAttempts) {
				t.Fatalf("attempts por claim esperados %v, fueron %v", wantAttempts, h.repo.claimedAttempts)
			}
			if h.repo.req.Attempts != maxAttempts {
				t.Fatalf("attempts final esperado %d, fue %d", maxAttempts, h.repo.req.Attempts)
			}
			if h.repo.req.Status != StatusFailed {
				t.Fatalf("tras el último fallo retryable debe quedar FAILED, fue %v", h.repo.req.Status)
			}
			h.assertLastError(msgExhausted)
			if h.log.count("repo.retrying") != maxAttempts-1 {
				t.Fatalf("esperados %d retries, hubo %d", maxAttempts-1, h.log.count("repo.retrying"))
			}
			// Una espera entre intentos consecutivos: 2 s, 4 s, 8 s...
			wantSleeps := make([]time.Duration, 0, maxAttempts)
			for i := 1; i < maxAttempts; i++ {
				wantSleeps = append(wantSleeps, retryBackoff(i))
			}
			if !slices.Equal(h.sleeps, wantSleeps) {
				t.Fatalf("esperas esperadas %v, fueron %v", wantSleeps, h.sleeps)
			}
			// El limiter se consulta una vez por intento, antes de cada Groq.
			if h.log.count("limiter.wait") != maxAttempts {
				t.Fatalf("el limiter debe consultarse una vez por intento: %d", h.log.count("limiter.wait"))
			}
			h.assertAckedOnlyAfter("repo.failed")
		})
	}
}

// El valor por defecto es 4 y un valor no válido cae a ese default.
func TestNewProcessor_MaxAttemptsDefault(t *testing.T) {
	for _, configured := range []int{0, -1} {
		if got := NewProcessor(ProcessorDeps{MaxAttempts: configured}).maxAttempts; got != 4 {
			t.Errorf("MaxAttempts=%d: esperado default 4, fue %d", configured, got)
		}
	}
	if got := NewProcessor(ProcessorDeps{MaxAttempts: 7}).maxAttempts; got != 7 {
		t.Errorf("un valor válido debe respetarse, fue %d", got)
	}
}

// ---------------------------------------------------------------------------
// Groq: retryable, Retry-After y errores definitivos.
// ---------------------------------------------------------------------------

func TestProcessor_GroqRetryable_RetriesThenSucceeds(t *testing.T) {
	h := newHarness(t)
	h.groq.steps = []suggestStep{{err: retryableProviderError()}, {suggestion: goodSuggestion}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if h.groq.calls != 2 || h.repo.req.Status != StatusCompleted {
		t.Fatalf("esperado 2 llamadas y COMPLETED: %d / %v", h.groq.calls, h.repo.req.Status)
	}
	h.assertEvents(
		"queue.claim",
		"repo.claim", "likes", "limiter.wait", "groq", "repo.retrying", "sleep 2s",
		"repo.claim", "likes", "limiter.wait", "groq", "resolve", "repo.complete",
		"queue.ack",
	)
}

func TestProcessor_RetryAfter_WaitIsMaxOfBackoffAndRetryAfter(t *testing.T) {
	cases := []struct {
		name       string
		failures   int // cuántos 429 consecutivos antes del éxito
		retryAfter time.Duration
		wantSleeps []time.Duration
	}{
		{"Retry-After mayor que el backoff", 1, 30 * time.Second, []time.Duration{30 * time.Second}},
		{"el backoff gana al Retry-After menor", 1, 1 * time.Second, []time.Duration{2 * time.Second}},
		{"sin Retry-After usa el backoff", 1, 0, []time.Duration{2 * time.Second}},
		{"en el 2.º retry el backoff es 4 s", 2, 3 * time.Second, []time.Duration{3 * time.Second, 4 * time.Second}},
		// Retry-After NO se recorta al tope del backoff (60 s): se respeta el valor de Groq.
		{"un segundo por encima del tope del backoff", 1, retryBackoffMax + time.Second, []time.Duration{retryBackoffMax + time.Second}},
		{"varios minutos", 1, 10 * time.Minute, []time.Duration{10 * time.Minute}},
		{"dos horas", 1, 2 * time.Hour, []time.Duration{2 * time.Hour}},
		{"24 horas (clamp defensivo del provider)", 1, 24 * time.Hour, []time.Duration{24 * time.Hour}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			steps := []suggestStep{}
			for i := 0; i < c.failures; i++ {
				steps = append(steps, suggestStep{err: &ProviderError{Retryable: true, StatusCode: 429, RetryAfter: c.retryAfter, Reason: "respuesta HTTP 429"}})
			}
			h.groq.steps = append(steps, suggestStep{suggestion: goodSuggestion})

			if err := h.run(); err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			if !slices.Equal(h.sleeps, c.wantSleeps) {
				t.Fatalf("esperas esperadas %v, fueron %v", c.wantSleeps, h.sleeps)
			}
			if h.repo.req.Status != StatusCompleted {
				t.Fatalf("un Retry-After alto no debe fallar la request: %v", h.repo.req.Status)
			}
		})
	}
}

// Un Retry-After grande NO convierte la request en FAILED: queda RETRYING
// durante la espera (y luego se reintenta).
func TestProcessor_LargeRetryAfter_DoesNotFail_StaysRetryingWhileWaiting(t *testing.T) {
	h := newHarness(t)
	h.groq.steps = []suggestStep{{err: &ProviderError{Retryable: true, StatusCode: 429, RetryAfter: 3 * time.Hour}}, {suggestion: goodSuggestion}}
	var statusWhileWaiting Status
	h.sleepHook = func(ctx context.Context) error {
		statusWhileWaiting = h.repo.req.Status
		return nil
	}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if statusWhileWaiting != StatusRetrying {
		t.Fatalf("durante la espera la request debe estar RETRYING, estaba %v", statusWhileWaiting)
	}
	if h.log.count("repo.failed") != 0 {
		t.Fatalf("no debe persistirse FAILED por un Retry-After grande: %q", h.log.events)
	}
	if !slices.Equal(h.sleeps, []time.Duration{3 * time.Hour}) {
		t.Fatalf("debe esperarse el Retry-After completo: %v", h.sleeps)
	}
	if h.repo.req.Status != StatusCompleted || h.groq.calls != 2 {
		t.Fatalf("tras la espera se reintenta y completa: %v con %d llamadas", h.repo.req.Status, h.groq.calls)
	}
}

// La espera larga sigue siendo cancelable: el shutdown la interrumpe, la
// request queda RETRYING (no FAILED) y no hay Ack.
func TestProcessor_LargeRetryAfter_ShutdownInterruptsWait(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := cancelable()
	defer cancel()
	h.groq.steps = []suggestStep{{err: &ProviderError{Retryable: true, StatusCode: 429, RetryAfter: 24 * time.Hour}}}
	h.sleepHook = func(ctx context.Context) error {
		cancel()
		return nil
	}

	err := h.p.processOne(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}
	h.assertNoAck()
	if h.log.count("repo.failed") != 0 || h.groq.calls != 1 {
		t.Fatalf("el shutdown durante la espera no falla ni reintenta: %q", h.log.events)
	}
	if h.repo.req.Status != StatusRetrying {
		t.Fatalf("debe quedar RETRYING, quedó %v", h.repo.req.Status)
	}
}

// Un Retry-After alto en el ÚLTIMO intento no espera: se agotaron los intentos.
func TestProcessor_LargeRetryAfter_OnLastAttempt_FailsExhaustedWithoutWaiting(t *testing.T) {
	h := newHarness(t)
	h.p.maxAttempts = 2
	h.groq.steps = []suggestStep{{err: &ProviderError{Retryable: true, StatusCode: 429, RetryAfter: time.Hour}}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	// Solo se espera entre el intento 1 y el 2; tras el 2.º (último) no hay espera.
	if !slices.Equal(h.sleeps, []time.Duration{time.Hour}) {
		t.Fatalf("esperas: %v", h.sleeps)
	}
	if h.repo.req.Status != StatusFailed || h.repo.req.Attempts != 2 {
		t.Fatalf("esperado FAILED con attempts=2, fue %v/%d", h.repo.req.Status, h.repo.req.Attempts)
	}
	h.assertLastError(msgExhausted)
}

func TestProcessor_GroqDefinitiveError_FailsWithoutRetry(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 422} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			h := newHarness(t)
			h.groq.steps = []suggestStep{{err: &ProviderError{Retryable: false, StatusCode: status, Reason: fmt.Sprintf("respuesta HTTP %d", status), Detail: "SECRETO-DETALLE-INTERNO"}}}

			if err := h.run(); err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			h.assertEvents("queue.claim", "repo.claim", "likes", "limiter.wait", "groq", "repo.failed", "queue.ack")
			h.assertLastError(msgPermanent)
			if len(h.sleeps) != 0 {
				t.Fatalf("un error definitivo no espera: %v", h.sleeps)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// TMDB.
// ---------------------------------------------------------------------------

func TestProcessor_TMDBTemporary_RetriesThenSucceeds(t *testing.T) {
	h := newHarness(t)
	temporary := fmt.Errorf("buscando en TMDB: %w", fmt.Errorf("%w: status 503", movies.ErrUpstream))
	h.resolver.steps = []resolveStep{{err: temporary}, {rec: goodRecommend}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if h.resolver.calls != 2 || h.repo.req.Status != StatusCompleted || h.repo.req.Attempts != 2 {
		t.Fatalf("esperado retry y COMPLETED: resolve=%d %v/%d", h.resolver.calls, h.repo.req.Status, h.repo.req.Attempts)
	}
	if !slices.Equal(h.sleeps, []time.Duration{2 * time.Second}) {
		t.Fatalf("esperas: %v", h.sleeps)
	}
}

func TestProcessor_TMDBPermanent_FailsWithoutRetry(t *testing.T) {
	h := newHarness(t)
	permanent := fmt.Errorf("buscando en TMDB: %w", fmt.Errorf("%w: status 401: %w", movies.ErrUpstream, movies.ErrUpstreamPermanent))
	h.resolver.steps = []resolveStep{{err: permanent}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	h.assertEvents("queue.claim", "repo.claim", "likes", "limiter.wait", "groq", "resolve", "repo.failed", "queue.ack")
	h.assertLastError(msgPermanent)
}

// Un error que no se sabe clasificar es definitivo: no se reintenta a ciegas.
func TestProcessor_UnknownError_FailsWithoutRetry(t *testing.T) {
	h := newHarness(t)
	h.resolver.steps = []resolveStep{{err: errors.New("algo inesperado con TOKEN-SECRETO")}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if h.groq.calls != 1 {
		t.Fatalf("no debe reintentarse un error desconocido: %d llamadas", h.groq.calls)
	}
	h.assertLastError(msgPermanent)
}

// ---------------------------------------------------------------------------
// Rate limiter.
// ---------------------------------------------------------------------------

func TestProcessor_Limiter_IsWaitedBeforeEachGroqCall(t *testing.T) {
	h := newHarness(t)
	h.groq.steps = []suggestStep{{err: retryableProviderError()}, {suggestion: goodSuggestion}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	// Cada "groq" debe estar inmediatamente precedido por un "limiter.wait".
	for i, e := range h.log.events {
		if e == "groq" && (i == 0 || h.log.events[i-1] != "limiter.wait") {
			t.Fatalf("Groq se llamó sin esperar al limiter: %q", h.log.events)
		}
	}
	if h.log.count("limiter.wait") != 2 {
		t.Fatalf("una espera del limiter por cada llamada a Groq: %d", h.log.count("limiter.wait"))
	}
}

func TestProcessor_Limiter_DoesNotGuardTMDB(t *testing.T) {
	h := newHarness(t)
	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	// Un solo Wait por intento, aunque haya una llamada a Groq y una a TMDB.
	if h.log.count("limiter.wait") != 1 || h.resolver.calls != 1 {
		t.Fatalf("el limiter solo limita a Groq: waits=%d resolve=%d", h.log.count("limiter.wait"), h.resolver.calls)
	}
}

func TestProcessor_Limiter_NonContextError_FailsWithoutCallingGroq(t *testing.T) {
	h := newHarness(t)
	h.limiter.err = errors.New("limiter roto")

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if h.groq.calls != 0 || h.resolver.calls != 0 {
		t.Fatal("si el limiter falla no debe llamarse a Groq ni a TMDB")
	}
	h.assertLastError(msgPermanent)
}

// ---------------------------------------------------------------------------
// Cancelación / shutdown: ni FAILED ni Ack.
// ---------------------------------------------------------------------------

func TestProcessor_Shutdown_DuringWork_NoFailedNoAck(t *testing.T) {
	cases := map[string]func(h *harness, cancel context.CancelFunc){
		"durante el limiter": func(h *harness, cancel context.CancelFunc) {
			h.limiter.hook = cancel
			h.limiter.err = context.Canceled
		},
		"durante Groq": func(h *harness, cancel context.CancelFunc) {
			h.groq.steps = []suggestStep{{hook: cancel, err: context.Canceled}}
		},
		"durante Groq (error retryable con ctx cancelado)": func(h *harness, cancel context.CancelFunc) {
			h.groq.steps = []suggestStep{{hook: cancel, err: retryableProviderError()}}
		},
		"durante TMDB": func(h *harness, cancel context.CancelFunc) {
			h.resolver.steps = []resolveStep{{hook: cancel, err: context.Canceled}}
		},
		"durante TMDB (ErrUpstream con ctx cancelado)": func(h *harness, cancel context.CancelFunc) {
			h.resolver.steps = []resolveStep{{hook: cancel, err: fmt.Errorf("%w: context canceled", movies.ErrUpstream)}}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			ctx, cancel := cancelable()
			defer cancel()
			setup(h, cancel)

			err := h.p.processOne(ctx)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("se esperaba context.Canceled, fue %v", err)
			}
			h.assertNoAck()
			if h.log.count("repo.failed") != 0 || h.log.count("repo.retrying") != 0 || h.log.count("repo.complete") != 0 {
				t.Fatalf("el shutdown no debe cambiar el estado: %q", h.log.events)
			}
			if h.log.count("queue.requeue") != 0 {
				t.Fatal("el shutdown deja el mensaje en processing; el reclaim del arranque lo recupera")
			}
			// Queda PROCESSING: ClaimForProcessing lo acepta al reiniciar.
			if h.repo.req.Status != StatusProcessing {
				t.Fatalf("la request debe quedar en PROCESSING, quedó %v", h.repo.req.Status)
			}
		})
	}
}

func TestProcessor_Shutdown_DuringBackoff_LeavesRetryingAndNoAck(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := cancelable()
	defer cancel()
	h.groq.steps = []suggestStep{{err: retryableProviderError()}}
	h.sleepHook = func(ctx context.Context) error {
		cancel() // SIGTERM durante la espera del backoff
		return nil
	}

	err := h.p.processOne(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}
	h.assertNoAck()
	if h.log.count("repo.failed") != 0 {
		t.Fatal("el shutdown durante el backoff no debe marcar FAILED")
	}
	if h.groq.calls != 1 {
		t.Fatalf("no debe empezar otro intento tras el shutdown: %d llamadas", h.groq.calls)
	}
	// Ya estaba RETRYING: el reclaim posterior lo retoma (ClaimForProcessing acepta RETRYING).
	if h.repo.req.Status != StatusRetrying {
		t.Fatalf("la request debe quedar en RETRYING, quedó %v", h.repo.req.Status)
	}
}

func TestProcessor_Shutdown_Run_DoesNotLogOrLoopAfterCancel(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := cancelable()
	h.groq.steps = []suggestStep{{hook: cancel, err: context.Canceled}}

	done := make(chan struct{})
	go func() { h.p.Run(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run debe terminar tras la cancelación del contexto")
	}
	h.assertNoAck()
}

// ---------------------------------------------------------------------------
// Persistencia: errores de PostgreSQL y guards.
// ---------------------------------------------------------------------------

func TestProcessor_Complete_Error_NoAck_RequeuesForRecovery(t *testing.T) {
	h := newHarness(t)
	dbErr := errors.New("postgres down")
	h.repo.errs["complete"] = []error{dbErr}

	err := h.run()
	if !errors.Is(err, dbErr) {
		t.Fatalf("el error de Complete debe propagarse: %v", err)
	}
	h.assertNoAck()
	// Trabajo recuperable: vuelve a pending y se espera un backoff.
	if h.log.count("queue.requeue") != 1 || !slices.Equal(h.sleeps, []time.Duration{infraErrorBackoff}) {
		t.Fatalf("esperado 1 Requeue y un backoff de infraestructura: %q %v", h.log.events, h.sleeps)
	}
	if h.repo.req.Status != StatusProcessing {
		t.Fatalf("la request debe seguir PROCESSING (recuperable), es %v", h.repo.req.Status)
	}
	if h.repo.completed != nil {
		t.Fatal("no debe haberse persistido nada")
	}
}

// La request recuperada tras ese fallo puede completarse en el siguiente ciclo.
func TestProcessor_Complete_ErrorThenRecovery_Completes(t *testing.T) {
	h := newHarness(t)
	h.repo.errs["complete"] = []error{errors.New("postgres down")}

	_ = h.run() // primer ciclo: falla Complete, queda PROCESSING y el mensaje vuelve a pending
	h.log.events = nil
	if err := h.run(); err != nil { // el mismo mensaje se reclama de nuevo
		t.Fatalf("error inesperado en la recuperación: %v", err)
	}
	if h.repo.req.Status != StatusCompleted {
		t.Fatalf("la recuperación debe completar la request, quedó %v", h.repo.req.Status)
	}
	if h.repo.req.Attempts != 2 {
		t.Fatalf("la recuperación reclama de nuevo: attempts=2, fue %d", h.repo.req.Attempts)
	}
	h.assertAckedOnlyAfter("repo.complete")
}

func TestProcessor_Complete_False_AcksWithoutInventingState(t *testing.T) {
	h := newHarness(t)
	h.repo.forceFalse["complete"] = true

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	h.assertAckedOnlyAfter("repo.complete")
	if h.log.count("repo.failed") != 0 || h.log.count("repo.retrying") != 0 {
		t.Fatalf("no debe inventarse ningún estado: %q", h.log.events)
	}
	if h.groq.calls != 1 {
		t.Fatal("una request obsoleta no se reintenta")
	}
}

func TestProcessor_MarkRetrying_Error_NoAck_NoWorkLost(t *testing.T) {
	h := newHarness(t)
	dbErr := errors.New("postgres down")
	h.groq.steps = []suggestStep{{err: retryableProviderError()}}
	h.repo.errs["retrying"] = []error{dbErr}

	err := h.run()
	if !errors.Is(err, dbErr) {
		t.Fatalf("el error debe propagarse: %v", err)
	}
	h.assertNoAck()
	if h.log.count("queue.requeue") != 1 {
		t.Fatalf("el mensaje debe volver a pending para no perder el trabajo: %q", h.log.events)
	}
	if h.groq.calls != 1 {
		t.Fatalf("no debe seguirse intentando tras el fallo: %d llamadas", h.groq.calls)
	}
	// Solo el backoff de infraestructura, no la espera del retry.
	if !slices.Equal(h.sleeps, []time.Duration{infraErrorBackoff}) {
		t.Fatalf("esperas: %v", h.sleeps)
	}
}

func TestProcessor_MarkRetrying_False_AcksAsStale(t *testing.T) {
	h := newHarness(t)
	h.groq.steps = []suggestStep{{err: retryableProviderError()}}
	h.repo.forceFalse["retrying"] = true

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	h.assertAckedOnlyAfter("repo.retrying")
	if h.groq.calls != 1 || len(h.sleeps) != 0 {
		t.Fatalf("una request obsoleta no se reintenta: groq=%d sleeps=%v", h.groq.calls, h.sleeps)
	}
}

func TestProcessor_MarkProcessingFailed_Error_NoAck(t *testing.T) {
	h := newHarness(t)
	dbErr := errors.New("postgres down")
	h.likes.list = nil // camino que termina en FAILED
	h.repo.errs["failed"] = []error{dbErr}

	err := h.run()
	if !errors.Is(err, dbErr) {
		t.Fatalf("el error debe propagarse: %v", err)
	}
	h.assertNoAck()
	if h.log.count("queue.requeue") != 1 {
		t.Fatalf("el mensaje debe volver a pending: %q", h.log.events)
	}
	if h.repo.req.Status == StatusFailed {
		t.Fatal("el FAILED no quedó persistido")
	}
}

func TestProcessor_MarkProcessingFailed_False_Acks(t *testing.T) {
	h := newHarness(t)
	h.likes.list = nil
	h.repo.forceFalse["failed"] = true

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	h.assertAckedOnlyAfter("repo.failed")
}

func TestProcessor_ListLikesError_NoAck_NoProviders(t *testing.T) {
	h := newHarness(t)
	dbErr := errors.New("postgres down")
	h.likes.err = dbErr

	err := h.run()
	if !errors.Is(err, dbErr) {
		t.Fatalf("el error debe propagarse: %v", err)
	}
	h.assertNoAck()
	if h.groq.calls != 0 || h.resolver.calls != 0 || h.log.count("queue.requeue") != 1 {
		t.Fatalf("no debe llamarse a proveedores y el mensaje debe volver a pending: %q", h.log.events)
	}
}

func TestProcessor_AckError_IsReturned(t *testing.T) {
	h := newHarness(t)
	h.queue.ackErr = ErrQueue

	if err := h.run(); !errors.Is(err, ErrQueue) {
		t.Fatalf("un fallo del Ack debe propagarse: %v", err)
	}
	// El estado terminal ya quedó persistido: el mensaje solo queda en
	// processing hasta el próximo reinicio, sin repetir trabajo.
	if h.repo.req.Status != StatusCompleted {
		t.Fatalf("el estado terminal ya estaba persistido: %v", h.repo.req.Status)
	}
}

// ---------------------------------------------------------------------------
// Crash / recovery.
// ---------------------------------------------------------------------------

func TestProcessor_Recovery_ProcessingRequestContinues(t *testing.T) {
	h := newHarness(t)
	h.repo.req.Status = StatusProcessing // el worker murió durante el intento 2
	h.repo.req.Attempts = 2

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if h.repo.req.Status != StatusCompleted || h.repo.req.Attempts != 3 {
		t.Fatalf("la recuperación cuenta como un intento más: esperado COMPLETED/3, fue %v/%d", h.repo.req.Status, h.repo.req.Attempts)
	}
	h.assertAckedOnlyAfter("repo.complete")
}

func TestProcessor_Recovery_RetryingRequestContinues(t *testing.T) {
	h := newHarness(t)
	h.repo.req.Status = StatusRetrying
	h.repo.req.Attempts = 1

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if h.repo.req.Status != StatusCompleted || h.repo.req.Attempts != 2 {
		t.Fatalf("esperado COMPLETED/2, fue %v/%d", h.repo.req.Status, h.repo.req.Attempts)
	}
}

// Recuperar un PROCESSING con todos los intentos ya consumidos: el claim deja la
// request en FAILED sin incrementar attempts, y el Processor solo ackea. Cero
// proveedores, cero llamadas a MarkProcessingFailed (el claim ya persistió el
// terminal).
func TestProcessor_Recovery_AttemptsExhausted_FailsWithoutProviders(t *testing.T) {
	h := newHarness(t)
	h.repo.req.Status = StatusProcessing
	h.repo.req.Attempts = h.p.maxAttempts // murió durante el último intento

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	h.assertEvents("queue.claim", "repo.claim", "queue.ack")
	if h.groq.calls != 0 || h.resolver.calls != 0 || h.log.count("likes") != 0 || h.log.count("limiter.wait") != 0 {
		t.Fatal("con los intentos agotados no debe llamarse a ningún proveedor")
	}
	if h.repo.req.Status != StatusFailed {
		t.Fatalf("esperado FAILED, fue %v", h.repo.req.Status)
	}
	h.assertLastError(msgExhausted)
	if h.repo.req.Attempts != h.p.maxAttempts {
		t.Fatalf("attempts NO debe superar el máximo (%d), fue %d", h.p.maxAttempts, h.repo.req.Attempts)
	}
	h.assertAckedOnlyAfter("repo.claim")
}

// Cualquier estado de origen con attempts >= max se cierra igual, también
// cuando maxAttempts se redujo respecto de una request existente. attempts no
// se incrementa ni se toca.
func TestProcessor_Recovery_AttemptsAtOrAboveMax_AnyOriginStatus_Fails(t *testing.T) {
	cases := []struct {
		name     string
		status   Status
		attempts int
		max      int
	}{
		{"PROCESSING con attempts == max", StatusProcessing, 4, 4},
		{"RETRYING con attempts == max", StatusRetrying, 4, 4},
		{"PROCESSING con max reducido", StatusProcessing, 3, 2},
		{"RETRYING con max reducido", StatusRetrying, 3, 2},
		{"PENDING con attempts ya alto", StatusPending, 5, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.p.maxAttempts = c.max
			h.repo.req.Status = c.status
			h.repo.req.Attempts = c.attempts

			if err := h.run(); err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			h.assertEvents("queue.claim", "repo.claim", "queue.ack")
			if h.repo.req.Status != StatusFailed || h.repo.req.Attempts != c.attempts {
				t.Fatalf("esperado FAILED con attempts=%d intacto, fue %v/%d", c.attempts, h.repo.req.Status, h.repo.req.Attempts)
			}
			h.assertLastError(msgExhausted)
			if h.groq.calls != 0 || h.resolver.calls != 0 {
				t.Fatal("no debe llamarse a ningún proveedor")
			}
		})
	}
}

// Un intento interrumpido en el último intento (shutdown) cuenta como
// intento: al reiniciar la request se cierra como FAILED, sin proveedores y
// con attempts == max (nunca max+1).
func TestProcessor_ShutdownOnLastAttempt_RestartFailsWithoutProviders(t *testing.T) {
	h := newHarness(t)
	h.p.maxAttempts = 2
	h.resolver.steps = []resolveStep{{err: ErrAlreadyLiked}}

	ctx, cancel := cancelable()
	defer cancel()
	// Intento 1 falla (retryable); durante el intento 2 (el último) llega el shutdown.
	h.groq.steps = []suggestStep{{suggestion: goodSuggestion}, {hook: cancel, err: context.Canceled}}
	if err := h.p.processOne(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}
	if h.repo.req.Status != StatusProcessing || h.repo.req.Attempts != 2 {
		t.Fatalf("esperado PROCESSING con attempts=2, fue %v/%d", h.repo.req.Status, h.repo.req.Attempts)
	}

	callsBefore := h.groq.calls
	h.log.events = nil
	if err := h.run(); err != nil { // reinicio: el mismo mensaje se reclama de nuevo
		t.Fatalf("error inesperado tras el reinicio: %v", err)
	}
	h.assertEvents("queue.claim", "repo.claim", "queue.ack")
	if h.groq.calls != callsBefore {
		t.Fatal("tras el reinicio no debe haber ninguna llamada adicional a Groq")
	}
	if h.repo.req.Status != StatusFailed || h.repo.req.Attempts != 2 {
		t.Fatalf("esperado FAILED con attempts=2 (nunca 3), fue %v/%d", h.repo.req.Status, h.repo.req.Attempts)
	}
}

// El Processor delega el límite en el claim: le pasa su maxAttempts y el
// mensaje genérico de agotados en cada vuelta.
func TestProcessor_PassesMaxAttemptsAndExhaustedMessageToClaim(t *testing.T) {
	h := newHarness(t)
	h.p.maxAttempts = 3
	h.resolver.steps = []resolveStep{{err: ErrAlreadyLiked}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(h.repo.claimArgs) != 3 {
		t.Fatalf("una llamada al claim por intento, hubo %d", len(h.repo.claimArgs))
	}
	for _, a := range h.repo.claimArgs {
		if a.maxAttempts != 3 || a.message != msgExhausted {
			t.Fatalf("argumentos inesperados del claim: %+v", a)
		}
	}
}

// ---------------------------------------------------------------------------
// Seguridad: last_error genérico.
// ---------------------------------------------------------------------------

// Sea cual sea el fallo, lo persistido pertenece al conjunto de mensajes
// fijos: nunca el texto del error, el Detail del proveedor ni un secreto.
func TestProcessor_PersistedLastError_IsAlwaysGeneric(t *testing.T) {
	secret := "SECRETO-DETALLE-INTERNO"
	failures := map[string]struct {
		groq     error
		resolver error
		noLikes  bool
	}{
		"groq retryable":  {groq: &ProviderError{Retryable: true, StatusCode: 503, Reason: secret, Detail: secret}},
		"groq definitivo": {groq: &ProviderError{StatusCode: 401, Reason: secret, Detail: secret}},
		"groq 429 alto":   {groq: &ProviderError{Retryable: true, StatusCode: 429, RetryAfter: time.Hour, Detail: secret}},
		"ya likeada":      {resolver: fmt.Errorf("%w %s", ErrAlreadyLiked, secret)},
		"no resuelta":     {resolver: fmt.Errorf("%w: %s", ErrMovieNotResolved, secret)},
		"tmdb temporal":   {resolver: fmt.Errorf("%w: %s", movies.ErrUpstream, secret)},
		"tmdb permanente": {resolver: fmt.Errorf("%w: %s: %w", movies.ErrUpstream, secret, movies.ErrUpstreamPermanent)},
		"desconocido":     {resolver: errors.New(secret)},
		"sin likes":       {noLikes: true},
	}
	for name, f := range failures {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			if f.noLikes {
				h.likes.list = nil
			}
			if f.groq != nil {
				h.groq.steps = []suggestStep{{err: f.groq}}
			}
			if f.resolver != nil {
				h.resolver.steps = []resolveStep{{err: f.resolver}}
			}

			if err := h.run(); err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			if len(h.repo.lastErrors) == 0 {
				t.Fatal("se esperaba que se persistiera algún last_error")
			}
			for _, persisted := range h.repo.lastErrors {
				if !slices.Contains(allowedLastErrors, persisted) {
					t.Errorf("last_error fuera del conjunto de mensajes fijos: %q", persisted)
				}
				if strings.Contains(persisted, secret) {
					t.Errorf("last_error no debe contener detalles del error: %q", persisted)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Log del reintento: categoría genérica + espera, nunca detalles sensibles.
// ---------------------------------------------------------------------------

// captureLogs redirige el logger estándar a un buffer durante el test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(previous) })
	return &buf
}

func retryLogLines(buf *bytes.Buffer) []string {
	var lines []string
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, "se reintenta en") {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestProcessor_RetryLog_ShowsGenericCategoryAndWait(t *testing.T) {
	cases := []struct {
		name         string
		setup        func(h *harness)
		wantCategory string
		wantWait     string
		wantRetryAft string
	}{
		{"proveedor de IA temporal", func(h *harness) {
			h.groq.steps = []suggestStep{{err: retryableProviderError()}, {suggestion: goodSuggestion}}
		}, "error temporal del proveedor de IA", "se reintenta en 2s", "Retry-After 0s"},
		{"Retry-After largo", func(h *harness) {
			h.groq.steps = []suggestStep{{err: &ProviderError{Retryable: true, StatusCode: 429, RetryAfter: 2 * time.Hour, Detail: "SECRETO-DETALLE-INTERNO"}}, {suggestion: goodSuggestion}}
		}, "error temporal del proveedor de IA", "se reintenta en 2h0m0s", "Retry-After 2h0m0s"},
		{"sugerencia inutilizable", func(h *harness) {
			h.resolver.steps = []resolveStep{{err: ErrAlreadyLiked}, {rec: goodRecommend}}
		}, "sugerencia inutilizable", "se reintenta en 2s", "Retry-After 0s"},
		{"TMDB temporal", func(h *harness) {
			h.resolver.steps = []resolveStep{{err: fmt.Errorf("%w: status 503", movies.ErrUpstream)}, {rec: goodRecommend}}
		}, "error temporal de TMDB", "se reintenta en 2s", "Retry-After 0s"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			c.setup(h)
			buf := captureLogs(t)

			if err := h.run(); err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			lines := retryLogLines(buf)
			if len(lines) != 1 {
				t.Fatalf("se esperaba exactamente un log de reintento, hubo %d:\n%s", len(lines), buf.String())
			}
			line := lines[0]
			for _, want := range []string{"intento 1 de 4", c.wantCategory, c.wantWait, c.wantRetryAft} {
				if !strings.Contains(line, want) {
					t.Errorf("el log de reintento debe contener %q: %s", want, line)
				}
			}
		})
	}
}

// El log de reintento nunca incluye el detalle del error, los títulos de los
// likes, la sugerencia ni el reasoning.
func TestProcessor_RetryLog_NeverLeaksSensitiveData(t *testing.T) {
	h := newHarness(t)
	h.groq.steps = []suggestStep{
		{err: &ProviderError{Retryable: true, StatusCode: 503, Reason: "SECRETO-REASON", Detail: "SECRETO-DETALLE-INTERNO gsk_CLAVE-DE-PRUEBA"}},
		{suggestion: goodSuggestion},
	}
	buf := captureLogs(t)

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	lines := retryLogLines(buf)
	if len(lines) != 1 {
		t.Fatalf("se esperaba un log de reintento, hubo %d", len(lines))
	}
	for _, forbidden := range []string{
		"SECRETO-DETALLE-INTERNO", "SECRETO-REASON", "gsk_", // detalle del proveedor / claves
		"The Matrix", "Star Wars", // títulos de los likes (entrada del prompt)
		"Blade Runner", goodSuggestion.Reasoning, // sugerencia y reasoning
	} {
		if strings.Contains(lines[0], forbidden) {
			t.Errorf("el log de reintento no debe contener %q: %s", forbidden, lines[0])
		}
	}
}

// Sin reintento (éxito o fallo definitivo) no hay log de "se reintenta".
func TestProcessor_RetryLog_NotEmittedWithoutRetry(t *testing.T) {
	h := newHarness(t)
	buf := captureLogs(t)
	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if lines := retryLogLines(buf); len(lines) != 0 {
		t.Fatalf("no debe haber log de reintento en un éxito directo: %v", lines)
	}
}

// ---------------------------------------------------------------------------
// Funciones puras.
// ---------------------------------------------------------------------------

func TestRetryBackoff_ExponentialAndCapped(t *testing.T) {
	want := map[int]time.Duration{
		1: 2 * time.Second, 2: 4 * time.Second, 3: 8 * time.Second, 4: 16 * time.Second,
		5: 32 * time.Second, 6: 60 * time.Second, 7: 60 * time.Second, 1000: 60 * time.Second,
	}
	for attempt, expected := range want {
		if got := retryBackoff(attempt); got != expected {
			t.Errorf("retryBackoff(%d) = %v, esperado %v", attempt, got, expected)
		}
	}
}

func TestClassifyAttemptError(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		retryable  bool
		noLikes    bool
		retryAfter time.Duration
	}{
		{"ErrNoLikes", ErrNoLikes, false, true, 0},
		{"provider retryable", &ProviderError{Retryable: true, RetryAfter: 5 * time.Second}, true, false, 5 * time.Second},
		{"provider definitivo", &ProviderError{Retryable: false}, false, false, 0},
		{"no resuelta", ErrMovieNotResolved, true, false, 0},
		{"ya likeada", ErrAlreadyLiked, true, false, 0},
		{"tmdb temporal", fmt.Errorf("x: %w", movies.ErrUpstream), true, false, 0},
		{"tmdb permanente", fmt.Errorf("x: %w: %w", movies.ErrUpstream, movies.ErrUpstreamPermanent), false, false, 0},
		{"desconocido", errors.New("otro"), false, false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := classifyAttemptError(c.err)
			if got.retryable != c.retryable || got.noLikes != c.noLikes || got.retryAfter != c.retryAfter {
				t.Fatalf("clasificación inesperada: %+v", got)
			}
		})
	}
}

// ---- preferencias y parámetros en el procesador ----

func TestProcessor_PassesPreferencesGenreNamesAndParamsToTheModel(t *testing.T) {
	h := newHarness(t)
	h.repo.req.Params = RequestParams{Mood: "relaxed", Duration: "long", Note: "para el domingo", Locale: "en"}
	h.prefs.found = true
	h.prefs.prefs = profile.Preferences{
		FavoriteGenreIDs: []int{878, 28},
		AvoidedGenreIDs:  []int{27, 99999}, // 99999 ya no existe en TMDB: se omite
		TasteDescription: "giros inesperados",
	}
	h.genres.genres = []movies.Genre{{ID: 28, Name: "Action"}, {ID: 878, Name: "Science Fiction"}, {ID: 27, Name: "Horror"}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if len(h.groq.inputs) != 1 {
		t.Fatalf("se esperaba una llamada al modelo, hubo %d", len(h.groq.inputs))
	}
	got := h.groq.inputs[0]
	if len(got.FavoriteGenres) != 2 || got.FavoriteGenres[0] != "Science Fiction" || got.FavoriteGenres[1] != "Action" {
		t.Errorf("géneros preferidos inesperados: %v", got.FavoriteGenres)
	}
	if len(got.AvoidedGenres) != 1 || got.AvoidedGenres[0] != "Horror" {
		t.Errorf("géneros a evitar inesperados (el ID desconocido se omite): %v", got.AvoidedGenres)
	}
	if got.TasteDescription != "giros inesperados" || got.Params != h.repo.req.Params || len(got.Liked) != 2 {
		t.Errorf("entrada inesperada: %+v", got)
	}
	if h.prefs.lastUser != h.repo.req.UserID {
		t.Error("las preferencias deben leerse del usuario dueño de la solicitud")
	}
}

func TestProcessor_WithoutGenrePreferences_DoesNotAskTMDBForGenres(t *testing.T) {
	h := newHarness(t)
	h.prefs.found = true
	h.prefs.prefs = profile.Preferences{TasteDescription: "solo texto"}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if h.genres.calls != 0 {
		t.Fatalf("sin géneros elegidos no hace falta consultar TMDB, hubo %d llamadas", h.genres.calls)
	}
	if len(h.groq.inputs) != 1 || h.groq.inputs[0].TasteDescription != "solo texto" {
		t.Fatalf("la descripción debe llegar igual: %+v", h.groq.inputs)
	}
}

func TestProcessor_GenreLookupFailure_IsRetryableAndDoesNotCallTheModel(t *testing.T) {
	h := newHarness(t)
	h.prefs.found = true
	h.prefs.prefs = profile.Preferences{FavoriteGenreIDs: []int{28}}
	h.genres.err = movies.ErrUpstream

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if h.groq.calls != 0 || !slices.Contains(h.log.events, "repo.retrying") {
		t.Fatalf("un fallo temporal de TMDB debe reintentarse sin llamar al modelo (modelo=%d, eventos=%q)", h.groq.calls, h.log.events)
	}
	// Con el error persistente se agotan los intentos y termina FAILED.
	if h.repo.req.Status != StatusFailed || h.genres.calls != DefaultMaxAttempts {
		t.Fatalf("esperado FAILED tras %d intentos, fue %v con %d consultas", DefaultMaxAttempts, h.repo.req.Status, h.genres.calls)
	}
}

func TestProcessor_PreferencesReadFailure_IsInfrastructureFailure(t *testing.T) {
	h := newHarness(t)
	h.prefs.err = errors.New("postgres caído")

	err := h.run()

	if err == nil || h.groq.calls != 0 {
		t.Fatalf("se esperaba un fallo de infraestructura sin llamar al modelo (err=%v, modelo=%d)", err, h.groq.calls)
	}
	if !slices.Contains(h.log.events, "queue.requeue") || slices.Contains(h.log.events, "queue.ack") {
		t.Fatalf("el mensaje debe volver a la cola sin ack: %q", h.log.events)
	}
}

// ---- géneros a evitar ----

func TestProcessor_PassesAvoidedGenreIDsToTheResolver(t *testing.T) {
	h := newHarness(t)
	h.prefs.found = true
	h.prefs.prefs = profile.Preferences{FavoriteGenreIDs: []int{878}, AvoidedGenreIDs: []int{27, 53}}
	h.genres.genres = []movies.Genre{{ID: 878, Name: "Science Fiction"}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if len(h.resolver.avoided) != 1 || len(h.resolver.avoided[0]) != 2 || h.resolver.avoided[0][0] != 27 || h.resolver.avoided[0][1] != 53 {
		t.Fatalf("el resolver debe recibir los géneros a evitar del usuario: %v", h.resolver.avoided)
	}
}

func TestProcessor_AvoidedGenre_IsRejectedThenRetriedAskingNotToRepeatTheTitle(t *testing.T) {
	h := newHarness(t)
	h.groq.steps = []suggestStep{
		{suggestion: Suggestion{Title: "Terror en la casa", ReleaseYear: 2001, Reasoning: "a"}},
		{suggestion: Suggestion{Title: "Comedia familiar", ReleaseYear: 2010, Reasoning: "b"}},
	}
	h.resolver.steps = []resolveStep{{err: ErrAvoidedGenre}, {rec: goodRecommend}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if h.repo.req.Status != StatusCompleted || h.groq.calls != 2 {
		t.Fatalf("esperado COMPLETED tras 2 intentos, fue %v con %d llamadas al modelo", h.repo.req.Status, h.groq.calls)
	}
	if len(h.groq.inputs[0].Rejected) != 0 {
		t.Errorf("el primer intento no tiene descartadas: %v", h.groq.inputs[0].Rejected)
	}
	if got := h.groq.inputs[1].Rejected; len(got) != 1 || got[0] != "Terror en la casa" {
		t.Errorf("el segundo intento debe pedir no repetir la película descartada: %v", got)
	}
}

func TestProcessor_AvoidedGenre_NeverExceedsTheAttemptLimit(t *testing.T) {
	h := newHarness(t)
	h.resolver.steps = []resolveStep{{err: ErrAvoidedGenre}} // siempre incumple

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if h.repo.req.Status != StatusFailed {
		t.Fatalf("sin una película válida debe terminar FAILED, fue %v", h.repo.req.Status)
	}
	if h.groq.calls != DefaultMaxAttempts || h.resolver.calls != DefaultMaxAttempts {
		t.Fatalf("no debe superar los %d intentos: modelo=%d resolver=%d", DefaultMaxAttempts, h.groq.calls, h.resolver.calls)
	}
	if h.repo.req.Attempts != DefaultMaxAttempts {
		t.Fatalf("attempts debe quedar en el máximo, fue %d", h.repo.req.Attempts)
	}
}

func TestProcessor_AvoidedGenre_WithASingleAttemptDoesNotRetry(t *testing.T) {
	h := newHarness(t)
	h.p.maxAttempts = 1
	h.resolver.steps = []resolveStep{{err: ErrAvoidedGenre}}

	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if h.repo.req.Status != StatusFailed || h.groq.calls != 1 {
		t.Fatalf("con un solo intento no hay reintento: %v, %d llamadas", h.repo.req.Status, h.groq.calls)
	}
}

func TestProcessor_OtherUnusableSuggestions_AreAlsoNotRepeated(t *testing.T) {
	for name, cause := range map[string]error{"ya favorita": ErrAlreadyLiked, "no resuelta": ErrMovieNotResolved} {
		h := newHarness(t)
		h.groq.steps = []suggestStep{
			{suggestion: Suggestion{Title: "Primera", ReleaseYear: 2001, Reasoning: "a"}},
			{suggestion: Suggestion{Title: "Segunda", ReleaseYear: 2002, Reasoning: "b"}},
		}
		h.resolver.steps = []resolveStep{{err: cause}, {rec: goodRecommend}}

		if err := h.run(); err != nil {
			t.Fatalf("%s: error inesperado: %v", name, err)
		}
		if got := h.groq.inputs[1].Rejected; len(got) != 1 || got[0] != "Primera" {
			t.Errorf("%s: se esperaba descartar %q, fue %v", name, "Primera", got)
		}
	}
}

func TestProcessor_RejectedTitles_DoNotLeakBetweenRequests(t *testing.T) {
	h := newHarness(t)
	h.groq.steps = []suggestStep{{suggestion: goodSuggestion}}
	h.resolver.steps = []resolveStep{{err: ErrAvoidedGenre}, {rec: goodRecommend}}
	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	// Otra solicitud (mismo procesador): empieza sin descartadas.
	h.repo.req = Request{ID: h.requestID, UserID: h.repo.req.UserID, Status: StatusPending}
	h.queue.claimOK = true
	h.resolver.steps = []resolveStep{{rec: goodRecommend}}
	h.resolver.calls = 0
	before := len(h.groq.inputs)
	if err := h.run(); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if len(h.groq.inputs) <= before || len(h.groq.inputs[before].Rejected) != 0 {
		t.Fatalf("una solicitud nueva no hereda descartadas: %v", h.groq.inputs[before:])
	}
}

func TestProcessor_AsksForGenreNamesInTheRequestLanguage_SoItSharesTheCacheEntryWithTheAPI(t *testing.T) {
	for _, locale := range []string{"es", "en"} {
		h := newHarness(t)
		h.repo.req.Params = RequestParams{Locale: locale}
		h.prefs.found = true
		h.prefs.prefs = profile.Preferences{FavoriteGenreIDs: []int{28}}
		h.genres.genres = []movies.Genre{{ID: 28, Name: "Acción"}}

		if err := h.run(); err != nil {
			t.Fatalf("%s: error inesperado: %v", locale, err)
		}

		if len(h.genres.languages) != 1 || h.genres.languages[0] != locale {
			t.Errorf("%s: los géneros se piden en el idioma de la solicitud: %v", locale, h.genres.languages)
		}
		if got := h.groq.inputs[0].FavoriteGenres; len(got) != 1 || got[0] != "Acción" {
			t.Errorf("%s: el prompt debe llevar el nombre en ese idioma: %v", locale, got)
		}
	}
}
