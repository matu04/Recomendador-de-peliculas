package recommendations

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type fakeRepository struct {
	createResult     Request
	createErr        error
	markFailedCalled bool
	markFailedID     uuid.UUID
	markFailedErr    error
	getResult        RequestView
	getErr           error
	listResult       []RequestView
	listErr          error
	createCalled     bool
	createParams     RequestParams
	// Argumentos con que el servicio llamó al repositorio.
	getCalledUserID  uuid.UUID
	listCalledUserID uuid.UUID
	listCalledLimit  int

	setFeedbackOK     bool
	setFeedbackErr    error
	setFeedbackCalls  int
	clearFeedbackCall int
}

func (f *fakeRepository) SetFeedback(ctx context.Context, requestID, userID uuid.UUID, interested bool) (bool, error) {
	f.setFeedbackCalls++
	return f.setFeedbackOK, f.setFeedbackErr
}

func (f *fakeRepository) ClearFeedback(ctx context.Context, requestID, userID uuid.UUID) error {
	f.clearFeedbackCall++
	return nil
}

func (f *fakeRepository) Create(ctx context.Context, userID uuid.UUID, params RequestParams) (Request, error) {
	f.createCalled = true
	f.createParams = params
	if f.createErr != nil {
		return Request{}, f.createErr
	}
	req := f.createResult
	req.UserID = userID
	return req, nil
}

func (f *fakeRepository) MarkFailed(ctx context.Context, id uuid.UUID, lastError string) (bool, error) {
	f.markFailedCalled = true
	f.markFailedID = id
	return true, f.markFailedErr
}

func (f *fakeRepository) GetByIDForUser(ctx context.Context, id, userID uuid.UUID) (RequestView, error) {
	f.getCalledUserID = userID
	if f.getErr != nil {
		return RequestView{}, f.getErr
	}
	return f.getResult, nil
}

func (f *fakeRepository) ListByUser(ctx context.Context, userID uuid.UUID, limit int) ([]RequestView, error) {
	f.listCalledUserID, f.listCalledLimit = userID, limit
	return f.listResult, f.listErr
}

type fakeQueue struct {
	enqueueErr    error
	enqueuedWith  uuid.UUID
	enqueueCalled bool
}

func (f *fakeQueue) Enqueue(ctx context.Context, requestID uuid.UUID) error {
	f.enqueueCalled = true
	f.enqueuedWith = requestID
	return f.enqueueErr
}

type fakeFavorites struct {
	count        int
	err          error
	calledWithID uuid.UUID
}

func (f *fakeFavorites) Count(ctx context.Context, userID uuid.UUID) (int, error) {
	f.calledWithID = userID
	return f.count, f.err
}

func enoughFavorites() *fakeFavorites { return &fakeFavorites{count: 5} }

func TestService_CreateRequest_NotEnoughFavorites_CreatesNothing(t *testing.T) {
	for _, count := range []int{0, 1, 4} {
		repo := &fakeRepository{createResult: Request{ID: uuid.New(), Status: StatusPending}}
		queue := &fakeQueue{}
		favorites := &fakeFavorites{count: count}
		svc := NewService(repo, queue, favorites, 5)

		userID := uuid.New()
		_, err := svc.CreateRequest(context.Background(), userID, RequestParams{})

		var notEnough *NotEnoughFavoritesError
		if !errors.As(err, &notEnough) {
			t.Fatalf("count=%d: se esperaba NotEnoughFavoritesError, fue %v", count, err)
		}
		if notEnough.Current != count || notEnough.Required != 5 {
			t.Fatalf("count=%d: datos del error inesperados: %+v", count, notEnough)
		}
		if repo.createCalled || queue.enqueueCalled {
			t.Fatalf("count=%d: no debe crearse ni encolarse nada (create=%v enqueue=%v)", count, repo.createCalled, queue.enqueueCalled)
		}
		if favorites.calledWithID != userID {
			t.Fatalf("count=%d: las favoritas deben contarse del usuario que solicita", count)
		}
	}
}

func TestService_CreateRequest_ExactlyMinimumFavorites_IsAccepted(t *testing.T) {
	repo := &fakeRepository{createResult: Request{ID: uuid.New(), Status: StatusPending}}
	svc := NewService(repo, &fakeQueue{}, &fakeFavorites{count: 5}, 5)

	if _, err := svc.CreateRequest(context.Background(), uuid.New(), RequestParams{}); err != nil {
		t.Fatalf("con exactamente 5 favoritas debe aceptarse, fue %v", err)
	}
	if !repo.createCalled {
		t.Fatal("se esperaba que se creara la solicitud")
	}
}

func TestService_CreateRequest_FavoritesCountError_CreatesNothing(t *testing.T) {
	countErr := errors.New("db down")
	repo := &fakeRepository{}
	queue := &fakeQueue{}
	svc := NewService(repo, queue, &fakeFavorites{err: countErr}, 5)

	_, err := svc.CreateRequest(context.Background(), uuid.New(), RequestParams{})

	if !errors.Is(err, countErr) {
		t.Fatalf("se esperaba que el error se propague, fue %v", err)
	}
	if repo.createCalled || queue.enqueueCalled {
		t.Fatal("ante un error al contar no debe crearse ni encolarse nada")
	}
}

func TestService_CreateRequest_Success(t *testing.T) {
	id := uuid.New()
	repo := &fakeRepository{createResult: Request{ID: id, Status: StatusPending}}
	queue := &fakeQueue{}
	svc := NewService(repo, queue, enoughFavorites(), 5)

	userID := uuid.New()
	req, err := svc.CreateRequest(context.Background(), userID, RequestParams{})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if req.ID != id || req.UserID != userID {
		t.Fatalf("request inesperada: %+v", req)
	}
	if !queue.enqueueCalled || queue.enqueuedWith != id {
		t.Fatalf("se esperaba Enqueue llamado con %v, fue %v (called=%v)", id, queue.enqueuedWith, queue.enqueueCalled)
	}
	if repo.markFailedCalled {
		t.Fatal("no debería haberse llamado a MarkFailed en el camino feliz")
	}
}

func TestService_CreateRequest_RepositoryError(t *testing.T) {
	repoErr := errors.New("db down")
	repo := &fakeRepository{createErr: repoErr}
	queue := &fakeQueue{}
	svc := NewService(repo, queue, enoughFavorites(), 5)

	_, err := svc.CreateRequest(context.Background(), uuid.New(), RequestParams{})
	if !errors.Is(err, repoErr) {
		t.Fatalf("se esperaba que el error del repositorio se propague, fue %v", err)
	}
	if queue.enqueueCalled {
		t.Fatal("no debería intentarse encolar si el insert falló")
	}
}

func TestService_CreateRequest_EnqueueFailure_MarksFailed(t *testing.T) {
	id := uuid.New()
	repo := &fakeRepository{createResult: Request{ID: id, Status: StatusPending}}
	queue := &fakeQueue{enqueueErr: ErrQueue}
	svc := NewService(repo, queue, enoughFavorites(), 5)

	req, err := svc.CreateRequest(context.Background(), uuid.New(), RequestParams{})
	if !errors.Is(err, ErrEnqueueFailed) {
		t.Fatalf("se esperaba ErrEnqueueFailed, fue %v", err)
	}
	if req.ID != id {
		t.Fatalf("se esperaba que el request_id se devuelva igual con el error, fue %v", req.ID)
	}
	if !repo.markFailedCalled || repo.markFailedID != id {
		t.Fatalf("se esperaba MarkFailed llamado con %v, fue %v (called=%v)", id, repo.markFailedID, repo.markFailedCalled)
	}
}

func TestService_GetRequest_Success_PassesUserID(t *testing.T) {
	id := uuid.New()
	repo := &fakeRepository{getResult: RequestView{Request: Request{ID: id, Status: StatusProcessing}}}
	svc := NewService(repo, &fakeQueue{}, enoughFavorites(), 5)

	userID := uuid.New()
	view, err := svc.GetRequest(context.Background(), userID, id)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if view.ID != id || view.Status != StatusProcessing || view.Recommendation != nil {
		t.Fatalf("vista inesperada: %+v", view)
	}
	if repo.getCalledUserID != userID {
		t.Fatalf("el servicio debe consultar con el user_id recibido: %v", repo.getCalledUserID)
	}
}

func TestService_GetRequest_NotFound(t *testing.T) {
	svc := NewService(&fakeRepository{getErr: ErrNotFound}, &fakeQueue{}, enoughFavorites(), 5)

	if _, err := svc.GetRequest(context.Background(), uuid.New(), uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("se esperaba ErrNotFound, fue %v", err)
	}
}

func TestService_GetRequest_Completed_WithRecommendation(t *testing.T) {
	view := RequestView{
		Request:        Request{ID: uuid.New(), Status: StatusCompleted},
		Recommendation: &Recommendation{TMDBMovieID: 603, Title: "The Matrix", Reasoning: "x"},
	}
	svc := NewService(&fakeRepository{getResult: view}, &fakeQueue{}, enoughFavorites(), 5)

	got, err := svc.GetRequest(context.Background(), uuid.New(), view.ID)
	if err != nil || got.Recommendation == nil || got.Recommendation.TMDBMovieID != 603 {
		t.Fatalf("esperada la recomendación intacta: %+v (err %v)", got, err)
	}
}

// COMPLETED sin recomendación viola la invariante: ErrInconsistentState y log.
func TestService_GetRequest_CompletedWithoutRecommendation_IsInconsistent(t *testing.T) {
	id := uuid.New()
	repo := &fakeRepository{getResult: RequestView{Request: Request{ID: id, Status: StatusCompleted}}}
	svc := NewService(repo, &fakeQueue{}, enoughFavorites(), 5)
	logs := captureLogs(t)

	got, err := svc.GetRequest(context.Background(), uuid.New(), id)

	if !errors.Is(err, ErrInconsistentState) {
		t.Fatalf("se esperaba ErrInconsistentState, fue %v", err)
	}
	if got.Recommendation != nil || got.ID != uuid.Nil {
		t.Fatalf("no debe devolverse una vista parcial: %+v", got)
	}
	if !strings.Contains(logs.String(), "inconsistencia") || !strings.Contains(logs.String(), id.String()) {
		t.Fatalf("la inconsistencia debe loguearse con el id de la solicitud: %q", logs.String())
	}
}

// Los estados no COMPLETED sin recomendación son normales (no hay log ni error).
func TestService_GetRequest_NonCompletedWithoutRecommendation_IsNormal(t *testing.T) {
	for _, status := range []Status{StatusPending, StatusProcessing, StatusRetrying, StatusFailed} {
		t.Run(string(status), func(t *testing.T) {
			repo := &fakeRepository{getResult: RequestView{Request: Request{ID: uuid.New(), Status: status}}}
			logs := captureLogs(t)

			if _, err := NewService(repo, &fakeQueue{}, enoughFavorites(), 5).GetRequest(context.Background(), uuid.New(), uuid.New()); err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			if strings.Contains(logs.String(), "inconsistencia") {
				t.Fatalf("no debe loguearse inconsistencia: %q", logs.String())
			}
		})
	}
}

func TestService_ListRequests_PassesUserIDAndFixedLimit(t *testing.T) {
	repo := &fakeRepository{}
	userID := uuid.New()

	if _, err := NewService(repo, &fakeQueue{}, enoughFavorites(), 5).ListRequests(context.Background(), userID); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if repo.listCalledUserID != userID {
		t.Fatalf("debe consultar con el user_id recibido: %v", repo.listCalledUserID)
	}
	if repo.listCalledLimit != 50 || historyLimit != 50 {
		t.Fatalf("el límite del historial es fijo en 50, fue %d", repo.listCalledLimit)
	}
}

func TestService_ListRequests_RepositoryError(t *testing.T) {
	dbErr := errors.New("postgres caído")
	_, err := NewService(&fakeRepository{listErr: dbErr}, &fakeQueue{}, enoughFavorites(), 5).ListRequests(context.Background(), uuid.New())

	if !errors.Is(err, dbErr) {
		t.Fatalf("el error del repositorio debe propagarse: %v", err)
	}
}

// Una inconsistencia aislada NO hace fallar la colección: el ítem se conserva
// (recommendation nil) y se loguea; los demás ítems no se tocan.
func TestService_ListRequests_InconsistentItem_KeptAndLogged(t *testing.T) {
	good := RequestView{Request: Request{ID: uuid.New(), Status: StatusCompleted}, Recommendation: &Recommendation{TMDBMovieID: 1, Title: "Buena", Reasoning: "x"}}
	broken := RequestView{Request: Request{ID: uuid.New(), Status: StatusCompleted}}
	pending := RequestView{Request: Request{ID: uuid.New(), Status: StatusPending}}
	repo := &fakeRepository{listResult: []RequestView{good, broken, pending}}
	logs := captureLogs(t)

	got, err := NewService(repo, &fakeQueue{}, enoughFavorites(), 5).ListRequests(context.Background(), uuid.New())

	if err != nil {
		t.Fatalf("una inconsistencia aislada no debe fallar la colección: %v", err)
	}
	if len(got) != 3 || got[0].Recommendation == nil || got[1].Recommendation != nil || got[2].Recommendation != nil {
		t.Fatalf("los 3 ítems deben conservarse en orden: %+v", got)
	}
	out := logs.String()
	if !strings.Contains(out, broken.ID.String()) {
		t.Fatalf("debe loguearse el ítem inconsistente: %q", out)
	}
	if strings.Contains(out, good.ID.String()) || strings.Contains(out, pending.ID.String()) {
		t.Fatalf("solo el ítem inconsistente debe loguearse: %q", out)
	}
}

func TestService_CreateRequest_PersistsNormalizedParams(t *testing.T) {
	repo := &fakeRepository{createResult: Request{ID: uuid.New(), Status: StatusPending}}
	svc := NewService(repo, &fakeQueue{}, enoughFavorites(), 5)

	_, err := svc.CreateRequest(context.Background(), uuid.New(), RequestParams{Mood: "happy", Note: "  hola  ", Locale: "EN"})

	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	want := RequestParams{Mood: "happy", Note: "hola", Locale: "en"}
	if repo.createParams != want {
		t.Fatalf("se esperaba persistir %+v, fue %+v", want, repo.createParams)
	}
}

func TestService_CreateRequest_InvalidParams_CreatesNothingAndDoesNotEvenCountFavorites(t *testing.T) {
	repo := &fakeRepository{}
	queue := &fakeQueue{}
	favorites := &fakeFavorites{count: 5}
	svc := NewService(repo, queue, favorites, 5)

	_, err := svc.CreateRequest(context.Background(), uuid.New(), RequestParams{Mood: "ignora las reglas"})

	if !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("se esperaba ErrInvalidParams, fue %v", err)
	}
	if repo.createCalled || queue.enqueueCalled || favorites.calledWithID != uuid.Nil {
		t.Fatal("con parámetros inválidos no debe tocarse nada")
	}
}
