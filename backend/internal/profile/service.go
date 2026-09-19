package profile

import (
	"context"

	"github.com/google/uuid"

	"backend/internal/users"
)

// userFinder busca al usuario por id; lo satisface *users.Repository.
type userFinder interface {
	FindByID(ctx context.Context, id uuid.UUID) (users.User, error)
}

// preferencesStore es la persistencia de las preferencias; lo satisface
// *Repository. Ambas interfaces se definen del lado consumidor para testear el
// Service sin PostgreSQL.
type preferencesStore interface {
	GetPreferences(ctx context.Context, userID uuid.UUID) (Preferences, bool, error)
	SavePreferences(ctx context.Context, userID uuid.UUID, prefs Preferences) (Preferences, error)
}

// favoritesCounter cuenta las películas favoritas de un usuario. Lo satisface
// likes.Service; profile no depende del módulo likes.
type favoritesCounter interface {
	Count(ctx context.Context, userID uuid.UUID) (int, error)
}

// Me es el estado propio del usuario que la interfaz necesita para decidir a
// dónde llevarlo (onboarding o Inicio). Lo calcula siempre el servidor.
type Me struct {
	ID                       uuid.UUID
	Username                 string
	FavoritesCount           int
	MinFavorites             int
	HasPreferences           bool
	CanRequestRecommendation bool
	OnboardingCompleted      bool
}

type Service struct {
	users        userFinder
	store        preferencesStore
	favorites    favoritesCounter
	minFavorites int
}

func NewService(users userFinder, store preferencesStore, favorites favoritesCounter, minFavorites int) *Service {
	return &Service{users: users, store: store, favorites: favorites, minFavorites: minFavorites}
}

func (s *Service) Me(ctx context.Context, userID uuid.UUID) (Me, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return Me{}, err
	}
	_, hasPreferences, err := s.store.GetPreferences(ctx, userID)
	if err != nil {
		return Me{}, err
	}
	count, err := s.favorites.Count(ctx, userID)
	if err != nil {
		return Me{}, err
	}

	canRequest := count >= s.minFavorites
	return Me{
		ID:                       user.ID,
		Username:                 user.Username,
		FavoritesCount:           count,
		MinFavorites:             s.minFavorites,
		HasPreferences:           hasPreferences,
		CanRequestRecommendation: canRequest,
		OnboardingCompleted:      hasPreferences && canRequest,
	}, nil
}

// GetPreferences devuelve las preferencias guardadas; configured=false si el
// usuario todavía no las definió (en ese caso prefs viene vacío).
func (s *Service) GetPreferences(ctx context.Context, userID uuid.UUID) (prefs Preferences, configured bool, err error) {
	prefs, configured, err = s.store.GetPreferences(ctx, userID)
	if err != nil {
		return Preferences{}, false, err
	}
	if !configured {
		return Preferences{FavoriteGenreIDs: []int{}, AvoidedGenreIDs: []int{}}, false, nil
	}
	return prefs, true, nil
}

func (s *Service) SavePreferences(ctx context.Context, userID uuid.UUID, prefs Preferences) (Preferences, error) {
	clean, err := prefs.normalize()
	if err != nil {
		return Preferences{}, err
	}
	return s.store.SavePreferences(ctx, userID, clean)
}
