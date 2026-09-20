package profile

import (
	"context"
	"time"

	"github.com/google/uuid"

	"backend/internal/users"
)

// userStore es lo que el Service necesita de la tabla users; lo satisface
// *users.Repository. Todas las operaciones son sobre el usuario indicado, que
// sale siempre del token.
type userStore interface {
	FindByID(ctx context.Context, id uuid.UUID) (users.User, error)
	UpdateDisplayName(ctx context.Context, id uuid.UUID, displayName *string) (users.User, error)
	SetAvatar(ctx context.Context, id uuid.UUID, contentType string) (users.User, error)
	ClearAvatar(ctx context.Context, id uuid.UUID) (users.User, error)
}

// avatarFiles es el almacenamiento de las fotos; lo satisface *AvatarStore.
type avatarFiles interface {
	Save(userID uuid.UUID, ext string, data []byte) error
	Read(userID uuid.UUID, ext string) ([]byte, error)
	Delete(userID uuid.UUID, ext string)
	Prune(userID uuid.UUID, keepExt string)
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
	ID       uuid.UUID
	Username string
	// DisplayName es el nombre que se muestra (nombre visible o, si no hay, el
	// username); nunca está vacío.
	DisplayName              string
	HasAvatar                bool
	FavoritesCount           int
	MinFavorites             int
	HasPreferences           bool
	CanRequestRecommendation bool
	OnboardingCompleted      bool
}

type Service struct {
	users        userStore
	avatars      avatarFiles
	store        preferencesStore
	favorites    favoritesCounter
	minFavorites int
}

func NewService(users userStore, store preferencesStore, favorites favoritesCounter, minFavorites int) *Service {
	return &Service{users: users, store: store, favorites: favorites, minFavorites: minFavorites}
}

// WithAvatars habilita la foto de perfil con el almacenamiento indicado.
func (s *Service) WithAvatars(files avatarFiles) *Service {
	s.avatars = files
	return s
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
		DisplayName:              user.VisibleName(),
		HasAvatar:                user.HasAvatar(),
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

// Identity es lo que cambia al editar el perfil: cómo se ve el usuario.
type Identity struct {
	Username    string
	DisplayName string
	HasAvatar   bool
}

func identityOf(u users.User) Identity {
	return Identity{Username: u.Username, DisplayName: u.VisibleName(), HasAvatar: u.HasAvatar()}
}

// UpdateDisplayName guarda el nombre visible. nil o vacío lo quita y se vuelve a
// mostrar el username. El username de autenticación nunca cambia.
func (s *Service) UpdateDisplayName(ctx context.Context, userID uuid.UUID, raw *string) (Identity, error) {
	name, err := normalizeDisplayName(raw)
	if err != nil {
		return Identity{}, err
	}
	user, err := s.users.UpdateDisplayName(ctx, userID, name)
	if err != nil {
		return Identity{}, err
	}
	return identityOf(user), nil
}

// SetAvatar valida y guarda la foto (alta o reemplazo). El orden protege el
// estado anterior: primero se escribe el archivo nuevo, luego se actualiza la
// base y solo entonces se borran los archivos viejos de otro formato. Si la base
// falla, se deshace lo escrito y todo queda como antes.
func (s *Service) SetAvatar(ctx context.Context, userID uuid.UUID, data []byte) (Identity, error) {
	kind, err := detectAvatar(data)
	if err != nil {
		return Identity{}, err
	}
	previous, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return Identity{}, err
	}
	if err := s.avatars.Save(userID, kind.ext, data); err != nil {
		return Identity{}, err
	}
	user, err := s.users.SetAvatar(ctx, userID, kind.contentType)
	if err != nil {
		// Si el archivo nuevo no pisó a uno anterior (otro formato, o no había), se
		// retira; si lo pisó, la base sigue apuntando al mismo nombre.
		if previousExt, _ := avatarExtFor(stringOrEmpty(previous.AvatarContentType)); previousExt != kind.ext {
			s.avatars.Delete(userID, kind.ext)
		}
		return Identity{}, err
	}
	s.avatars.Prune(userID, kind.ext) // deja solo el archivo vigente
	return identityOf(user), nil
}

// RemoveAvatar elimina la foto y vuelve al avatar predeterminado. Idempotente.
func (s *Service) RemoveAvatar(ctx context.Context, userID uuid.UUID) (Identity, error) {
	user, err := s.users.ClearAvatar(ctx, userID)
	if err != nil {
		return Identity{}, err
	}
	s.avatars.Prune(userID, "")
	return identityOf(user), nil
}

// Avatar es la foto lista para servirse.
type Avatar struct {
	Data        []byte
	ContentType string
	UpdatedAt   time.Time
}

// GetAvatar devuelve la foto del propio usuario, o ErrNoAvatar.
func (s *Service) GetAvatar(ctx context.Context, userID uuid.UUID) (Avatar, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return Avatar{}, err
	}
	if user.AvatarContentType == nil || user.AvatarUpdatedAt == nil {
		return Avatar{}, ErrNoAvatar
	}
	ext, ok := avatarExtFor(*user.AvatarContentType)
	if !ok {
		return Avatar{}, ErrNoAvatar
	}
	data, err := s.avatars.Read(userID, ext)
	if err != nil {
		return Avatar{}, err
	}
	return Avatar{Data: data, ContentType: *user.AvatarContentType, UpdatedAt: *user.AvatarUpdatedAt}, nil
}

func stringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
