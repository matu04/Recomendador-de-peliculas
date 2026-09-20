package watched

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeRepo struct {
	upsertRating **int // rating recibido en el último Upsert
	upserts      int
	deletes      int
	clears       int
}

func (f *fakeRepo) Upsert(ctx context.Context, userID uuid.UUID, tmdbMovieID int, title string, posterPath *string, rating *int) (Watch, error) {
	f.upserts++
	f.upsertRating = &rating
	return Watch{TMDBMovieID: tmdbMovieID, Title: title, PosterPath: posterPath, Rating: rating}, nil
}

func (f *fakeRepo) Delete(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	f.deletes++
	return nil
}

func (f *fakeRepo) ClearRating(ctx context.Context, userID uuid.UUID, tmdbMovieID int) error {
	f.clears++
	return nil
}

func (f *fakeRepo) ListByUser(ctx context.Context, userID uuid.UUID) ([]Watch, error) {
	return nil, nil
}

func intPtr(v int) *int { return &v }

func TestService_MarkWatched_Validation(t *testing.T) {
	cases := []struct {
		name   string
		id     int
		title  string
		rating *int
		want   error
	}{
		{"id cero", 0, "Matrix", nil, ErrInvalidTMDBMovieID},
		{"id negativo", -1, "Matrix", nil, ErrInvalidTMDBMovieID},
		{"título vacío", 603, "   ", nil, ErrInvalidTitle},
		{"rating 0", 603, "Matrix", intPtr(0), ErrInvalidRating},
		{"rating 6", 603, "Matrix", intPtr(6), ErrInvalidRating},
		{"rating negativo", 603, "Matrix", intPtr(-3), ErrInvalidRating},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &fakeRepo{}
			_, err := NewService(repo).MarkWatched(t.Context(), uuid.New(), c.id, c.title, nil, c.rating)
			if !errors.Is(err, c.want) {
				t.Fatalf("esperado %v, fue %v", c.want, err)
			}
			if repo.upserts != 0 {
				t.Fatalf("no debe llegar al repositorio con datos inválidos")
			}
		})
	}
}

func TestService_MarkWatched_AcceptsRatingsOneToFiveAndNoRating(t *testing.T) {
	for _, rating := range []*int{nil, intPtr(1), intPtr(3), intPtr(5)} {
		repo := &fakeRepo{}
		if _, err := NewService(repo).MarkWatched(t.Context(), uuid.New(), 603, " Matrix ", nil, rating); err != nil {
			t.Fatalf("rating %v: %v", rating, err)
		}
		if repo.upserts != 1 || *repo.upsertRating != rating {
			t.Fatalf("el rating debe llegar tal cual al repositorio (nil = no tocar)")
		}
	}
}

func TestService_UnwatchAndClearRating_ValidateID(t *testing.T) {
	repo := &fakeRepo{}
	svc := NewService(repo)
	if err := svc.Unwatch(t.Context(), uuid.New(), 0); !errors.Is(err, ErrInvalidTMDBMovieID) {
		t.Fatalf("Unwatch: %v", err)
	}
	if err := svc.ClearRating(t.Context(), uuid.New(), -5); !errors.Is(err, ErrInvalidTMDBMovieID) {
		t.Fatalf("ClearRating: %v", err)
	}
	if repo.deletes+repo.clears != 0 {
		t.Fatalf("no debe tocar el repositorio con un id inválido")
	}
	if err := svc.Unwatch(t.Context(), uuid.New(), 5); err != nil || repo.deletes != 1 {
		t.Fatalf("Unwatch válido: %v", err)
	}
	if err := svc.ClearRating(t.Context(), uuid.New(), 5); err != nil || repo.clears != 1 {
		t.Fatalf("ClearRating válido: %v", err)
	}
}
