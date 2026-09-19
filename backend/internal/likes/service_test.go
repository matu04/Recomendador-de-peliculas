package likes

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeRepository struct {
	upsertCalledWith struct {
		userID      uuid.UUID
		tmdbMovieID int
		title       string
		posterPath  *string
	}
	deleteCalledWith struct {
		userID      uuid.UUID
		tmdbMovieID int
	}
	result Like
	list   []Like
	err    error
}

func (f *fakeRepository) Upsert(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string) (Like, error) {
	f.upsertCalledWith.userID = userID
	f.upsertCalledWith.tmdbMovieID = tmdbMovieID
	f.upsertCalledWith.title = title
	f.upsertCalledWith.posterPath = posterPath
	return f.result, f.err
}

func (f *fakeRepository) Delete(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	f.deleteCalledWith.userID = userID
	f.deleteCalledWith.tmdbMovieID = tmdbMovieID
	return f.err
}

func (f *fakeRepository) CountByUser(ctx context.Context, userID uuid.UUID) (int, error) {
	return len(f.list), f.err
}

func (f *fakeRepository) ListByUser(ctx context.Context, userID uuid.UUID) ([]Like, error) {
	return f.list, f.err
}

func TestService_Like_InvalidTMDBMovieID(t *testing.T) {
	for _, id := range []int{0, -1} {
		repo := &fakeRepository{}
		svc := NewService(repo)

		_, err := svc.Like(context.Background(), uuid.New(), id, "The Matrix", nil)
		if !errors.Is(err, ErrInvalidTMDBMovieID) {
			t.Fatalf("id=%d: se esperaba ErrInvalidTMDBMovieID, fue %v", id, err)
		}
	}
}

func TestService_Like_EmptyTitle(t *testing.T) {
	repo := &fakeRepository{}
	svc := NewService(repo)

	_, err := svc.Like(context.Background(), uuid.New(), 603, "", nil)
	if !errors.Is(err, ErrInvalidTitle) {
		t.Fatalf("se esperaba ErrInvalidTitle, fue %v", err)
	}
}

func TestService_Like_WhitespaceOnlyTitle(t *testing.T) {
	repo := &fakeRepository{}
	svc := NewService(repo)

	_, err := svc.Like(context.Background(), uuid.New(), 603, "   \t\n  ", nil)
	if !errors.Is(err, ErrInvalidTitle) {
		t.Fatalf("se esperaba ErrInvalidTitle, fue %v", err)
	}
}

func TestService_Like_TrimsTitleBeforePersisting(t *testing.T) {
	repo := &fakeRepository{result: Like{TMDBMovieID: 603, Title: "The Matrix"}}
	svc := NewService(repo)

	userID := uuid.New()
	_, err := svc.Like(context.Background(), userID, 603, "  The Matrix  ", nil)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if repo.upsertCalledWith.title != "The Matrix" {
		t.Fatalf("título esperado sin espacios, fue %q", repo.upsertCalledWith.title)
	}
	if repo.upsertCalledWith.userID != userID {
		t.Fatalf("userID pasado al repositorio no coincide")
	}
}

func TestService_Like_PropagatesRepositoryError(t *testing.T) {
	repoErr := errors.New("db down")
	repo := &fakeRepository{err: repoErr}
	svc := NewService(repo)

	_, err := svc.Like(context.Background(), uuid.New(), 603, "The Matrix", nil)
	if !errors.Is(err, repoErr) {
		t.Fatalf("se esperaba que el error del repositorio se propague, fue %v", err)
	}
}

func TestService_Unlike_InvalidTMDBMovieID(t *testing.T) {
	repo := &fakeRepository{}
	svc := NewService(repo)

	err := svc.Unlike(context.Background(), uuid.New(), 0)
	if !errors.Is(err, ErrInvalidTMDBMovieID) {
		t.Fatalf("se esperaba ErrInvalidTMDBMovieID, fue %v", err)
	}
}

func TestService_Unlike_CallsRepositoryDelete(t *testing.T) {
	repo := &fakeRepository{}
	svc := NewService(repo)

	userID := uuid.New()
	if err := svc.Unlike(context.Background(), userID, 603); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if repo.deleteCalledWith.userID != userID || repo.deleteCalledWith.tmdbMovieID != 603 {
		t.Fatalf("llamada a Delete inesperada: %+v", repo.deleteCalledWith)
	}
}

func TestService_List_ReturnsEmptySliceNotNil(t *testing.T) {
	repo := &fakeRepository{list: []Like{}}
	svc := NewService(repo)

	result, err := svc.List(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if result == nil {
		t.Fatal("se esperaba slice vacío, no nil")
	}
}

func TestService_List_ReturnsRepositoryResults(t *testing.T) {
	now := time.Now()
	repo := &fakeRepository{list: []Like{{TMDBMovieID: 603, Title: "The Matrix", CreatedAt: now}}}
	svc := NewService(repo)

	result, err := svc.List(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(result) != 1 || result[0].TMDBMovieID != 603 {
		t.Fatalf("resultado inesperado: %+v", result)
	}
}

func TestService_Count_ReturnsNumberOfFavorites(t *testing.T) {
	repo := &fakeRepository{list: []Like{{TMDBMovieID: 1}, {TMDBMovieID: 2}, {TMDBMovieID: 3}}}
	svc := NewService(repo)

	count, err := svc.Count(context.Background(), uuid.New())
	if err != nil || count != 3 {
		t.Fatalf("se esperaba 3 sin error, fue %d, %v", count, err)
	}
}

func TestService_Count_PropagatesRepositoryError(t *testing.T) {
	repoErr := errors.New("db down")
	svc := NewService(&fakeRepository{err: repoErr})

	if _, err := svc.Count(context.Background(), uuid.New()); !errors.Is(err, repoErr) {
		t.Fatalf("se esperaba el error del repositorio, fue %v", err)
	}
}
