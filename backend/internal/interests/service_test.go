package interests

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeRepo struct {
	items   map[int]Interest
	deleted []int
	err     error
}

func newFakeRepo() *fakeRepo { return &fakeRepo{items: map[int]Interest{}} }

func (f *fakeRepo) Upsert(ctx context.Context, userID uuid.UUID, id int, title string, poster *string) (Interest, error) {
	if f.err != nil {
		return Interest{}, f.err
	}
	i := Interest{TMDBMovieID: id, Title: title, PosterPath: poster, CreatedAt: time.Unix(0, 0)}
	f.items[id] = i
	return i, nil
}

func (f *fakeRepo) Delete(ctx context.Context, userID uuid.UUID, id int) error {
	f.deleted = append(f.deleted, id)
	delete(f.items, id)
	return f.err
}

func (f *fakeRepo) ListByUser(ctx context.Context, userID uuid.UUID) ([]Interest, error) {
	out := make([]Interest, 0, len(f.items))
	for _, i := range f.items {
		out = append(out, i)
	}
	return out, f.err
}

func TestService_Add_ValidatesAndTrims(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)

	got, err := svc.Add(t.Context(), uuid.New(), 603, "  The Matrix  ", nil)
	if err != nil || got.Title != "The Matrix" {
		t.Fatalf("debe recortar el título: %+v, %v", got, err)
	}
	if _, err := svc.Add(t.Context(), uuid.New(), 0, "X", nil); !errors.Is(err, ErrInvalidTMDBMovieID) {
		t.Fatalf("id inválido: %v", err)
	}
	if _, err := svc.Add(t.Context(), uuid.New(), 1, "   ", nil); !errors.Is(err, ErrInvalidTitle) {
		t.Fatalf("título vacío: %v", err)
	}
}

func TestService_Remove_ValidatesTheID(t *testing.T) {
	repo := newFakeRepo()
	svc := NewService(repo)

	if err := svc.Remove(t.Context(), uuid.New(), -1); !errors.Is(err, ErrInvalidTMDBMovieID) {
		t.Fatalf("id inválido: %v", err)
	}
	if err := svc.Remove(t.Context(), uuid.New(), 603); err != nil || len(repo.deleted) != 1 {
		t.Fatalf("debe delegar el borrado: %v %v", err, repo.deleted)
	}
}
