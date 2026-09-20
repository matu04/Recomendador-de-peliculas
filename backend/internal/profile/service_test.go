package profile

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/users"
)

// fakeUsers es un users.Repository en memoria, seguro para uso concurrente, con
// inyección de fallos de PostgreSQL.
type fakeUsers struct {
	mu   sync.Mutex
	user users.User
	err  error // falla TODAS las operaciones

	setAvatarErr error // falla SetAvatar sin aplicar el cambio
	// setAvatarAppliedThenErr aplica el cambio y aun así devuelve error (se cortó la
	// conexión al responder).
	setAvatarAppliedThenErr error
	clearErr                error
	// failFindAfterSetAvatar hace que FindByID falle después de un SetAvatar fallido
	// (PostgreSQL sigue caído al consultar el estado real).
	failFindAfterSetAvatar bool
	setAvatarFailed        bool
	// delay ensancha la ventana de carrera en las operaciones de escritura.
	delay time.Duration
}

func (f *fakeUsers) FindByID(ctx context.Context, id uuid.UUID) (users.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.find(id)
}

func (f *fakeUsers) find(id uuid.UUID) (users.User, error) {
	if f.err != nil || (f.failFindAfterSetAvatar && f.setAvatarFailed) {
		return users.User{}, errors.Join(f.err, errFindDown(f.failFindAfterSetAvatar && f.setAvatarFailed))
	}
	u := f.user
	u.ID = id
	return u, nil
}

func errFindDown(down bool) error {
	if down {
		return errors.New("postgres caído al consultar")
	}
	return nil
}

func (f *fakeUsers) UpdateDisplayName(ctx context.Context, id uuid.UUID, name *string) (users.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return users.User{}, f.err
	}
	f.user.DisplayName = name
	return f.find(id)
}

func (f *fakeUsers) SetAvatar(ctx context.Context, id uuid.UUID, contentType string, updatedAt time.Time) (users.User, error) {
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil || f.setAvatarErr != nil {
		f.setAvatarFailed = true
		return users.User{}, errors.Join(f.err, f.setAvatarErr)
	}
	f.user.AvatarContentType, f.user.AvatarUpdatedAt = &contentType, &updatedAt
	if f.setAvatarAppliedThenErr != nil {
		return users.User{}, f.setAvatarAppliedThenErr
	}
	return f.find(id)
}

func (f *fakeUsers) ClearAvatar(ctx context.Context, id uuid.UUID) (users.User, error) {
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil || f.clearErr != nil {
		return users.User{}, errors.Join(f.err, f.clearErr)
	}
	f.user.AvatarContentType, f.user.AvatarUpdatedAt = nil, nil
	return f.find(id)
}

// stored devuelve el estado actual de la fila (para las aserciones).
func (f *fakeUsers) stored() users.User {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.user
}

type fakeStore struct {
	prefs    Preferences
	found    bool
	err      error
	saved    *Preferences
	savedFor uuid.UUID
}

func (f *fakeStore) GetPreferences(ctx context.Context, userID uuid.UUID) (Preferences, bool, error) {
	return f.prefs, f.found, f.err
}

func (f *fakeStore) SavePreferences(ctx context.Context, userID uuid.UUID, prefs Preferences) (Preferences, error) {
	f.saved, f.savedFor = &prefs, userID
	prefs.UpdatedAt = time.Now()
	return prefs, f.err
}

type fakeFavorites struct {
	count int
	err   error
}

func (f *fakeFavorites) Count(ctx context.Context, userID uuid.UUID) (int, error) {
	return f.count, f.err
}

func newService(store *fakeStore, favorites int) *Service {
	return NewService(&fakeUsers{user: users.User{Username: "mateo"}}, store, &fakeFavorites{count: favorites}, 5)
}

func TestService_Me_OnboardingRequiresPreferencesAndMinimumFavorites(t *testing.T) {
	cases := []struct {
		name           string
		hasPreferences bool
		favorites      int
		wantCanRequest bool
		wantCompleted  bool
	}{
		{"nada hecho", false, 0, false, false},
		{"solo preferencias", true, 2, false, false},
		{"solo favoritas", false, 5, true, false},
		{"preferencias y 4 favoritas", true, 4, false, false},
		{"preferencias y 5 favoritas", true, 5, true, true},
		{"preferencias y más de 5", true, 9, true, true},
	}
	for _, tc := range cases {
		me, err := newService(&fakeStore{found: tc.hasPreferences}, tc.favorites).Me(context.Background(), uuid.New())
		if err != nil {
			t.Fatalf("%s: error inesperado: %v", tc.name, err)
		}
		if me.Username != "mateo" || me.MinFavorites != 5 || me.FavoritesCount != tc.favorites || me.HasPreferences != tc.hasPreferences {
			t.Errorf("%s: datos inesperados: %+v", tc.name, me)
		}
		if me.CanRequestRecommendation != tc.wantCanRequest || me.OnboardingCompleted != tc.wantCompleted {
			t.Errorf("%s: can=%v completed=%v, se esperaba can=%v completed=%v",
				tc.name, me.CanRequestRecommendation, me.OnboardingCompleted, tc.wantCanRequest, tc.wantCompleted)
		}
	}
}

func TestService_Me_PropagatesDependencyErrors(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]*Service{
		"usuario":      NewService(&fakeUsers{err: boom}, &fakeStore{}, &fakeFavorites{}, 5),
		"preferencias": NewService(&fakeUsers{}, &fakeStore{err: boom}, &fakeFavorites{}, 5),
		"favoritas":    NewService(&fakeUsers{}, &fakeStore{}, &fakeFavorites{err: boom}, 5),
	}
	for name, svc := range cases {
		if _, err := svc.Me(context.Background(), uuid.New()); !errors.Is(err, boom) {
			t.Errorf("%s: se esperaba propagar el error, fue %v", name, err)
		}
	}
}

func TestService_GetPreferences_NotConfiguredReturnsEmptyLists(t *testing.T) {
	prefs, configured, err := newService(&fakeStore{}, 0).GetPreferences(context.Background(), uuid.New())

	if err != nil || configured {
		t.Fatalf("se esperaba configured=false sin error, fue %v, %v", configured, err)
	}
	if prefs.FavoriteGenreIDs == nil || prefs.AvoidedGenreIDs == nil {
		t.Fatal("las listas vacías no deben ser nil")
	}
}

func TestService_SavePreferences_SavesTheNormalizedVersionForTheUser(t *testing.T) {
	store := &fakeStore{}
	userID := uuid.New()

	_, err := newService(store, 0).SavePreferences(context.Background(), userID, Preferences{
		FavoriteGenreIDs: []int{28, 28},
		TasteDescription: "  hola  ",
	})

	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if store.savedFor != userID || len(store.saved.FavoriteGenreIDs) != 1 || store.saved.TasteDescription != "hola" {
		t.Fatalf("se esperaba guardar lo normalizado para el usuario: %+v (para %v)", store.saved, store.savedFor)
	}
}

func TestService_SavePreferences_InvalidInputIsNotSaved(t *testing.T) {
	store := &fakeStore{}

	_, err := newService(store, 0).SavePreferences(context.Background(), uuid.New(),
		Preferences{FavoriteGenreIDs: []int{1}, AvoidedGenreIDs: []int{1}})

	if !errors.Is(err, ErrInvalidPreferences) || store.saved != nil {
		t.Fatalf("se esperaba rechazo sin guardar, fue %v (guardado=%v)", err, store.saved)
	}
}
