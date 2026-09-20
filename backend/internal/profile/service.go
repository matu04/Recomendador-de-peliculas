package profile

import (
	"context"
	"errors"
	"sync"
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
	SetAvatar(ctx context.Context, id uuid.UUID, contentType string, updatedAt time.Time) (users.User, error)
	ClearAvatar(ctx context.Context, id uuid.UUID) (users.User, error)
}

// avatarFiles es el almacenamiento de las fotos; lo satisface *AvatarStore.
type avatarFiles interface {
	Save(userID uuid.UUID, version int64, ext string, data []byte) error
	Read(userID uuid.UUID, version int64, ext string) ([]byte, error)
	Delete(userID uuid.UUID, version int64, ext string)
	Prune(userID uuid.UUID, keepVersion int64, keepExt string)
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
	avatarLocks  userLocks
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

// SetAvatar valida y guarda la foto (alta o reemplazo).
//
// Garantías: la foto vigente nunca se toca hasta que PostgreSQL confirma el cambio.
//
//  1. Se toma el candado del usuario: los reemplazos y bajas de un mismo usuario se
//     ejecutan de a uno (los de usuarios distintos, en paralelo).
//  2. Se escribe la foto nueva en un archivo NUEVO (su nombre lleva la versión, que
//     es el avatar_updated_at que se va a guardar): nunca pisa al anterior, aunque
//     sea del mismo formato.
//  3. Se actualiza la base. Si falla, se borra solo el archivo nuevo y el anterior
//     sigue disponible sin cambios.
//  4. Solo tras confirmarse, se borran las versiones viejas.
//
// Si la base devuelve un error pero el cambio sí se aplicó (por ejemplo, se cortó la
// conexión al responder), se consulta el estado real antes de borrar nada: no se
// elimina jamás un archivo que la base referencia.
func (s *Service) SetAvatar(ctx context.Context, userID uuid.UUID, data []byte) (Identity, error) {
	kind, err := detectAvatar(data)
	if err != nil {
		return Identity{}, err
	}
	defer s.avatarLocks.lock(userID)()

	previous, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return Identity{}, err
	}
	version := nextAvatarVersion(previous.AvatarUpdatedAt)
	if err := s.avatars.Save(userID, version.UnixMicro(), kind.ext, data); err != nil {
		return Identity{}, err
	}

	user, err := s.users.SetAvatar(ctx, userID, kind.contentType, version)
	if err != nil {
		current, lookupErr := s.users.FindByID(ctx, userID)
		switch {
		case lookupErr == nil && current.AvatarUpdatedAt != nil && current.AvatarUpdatedAt.Equal(version):
			user = current // el cambio sí se aplicó: se continúa como éxito
		case lookupErr == nil:
			s.avatars.Delete(userID, version.UnixMicro(), kind.ext) // no se aplicó: solo se retira lo nuevo
			return Identity{}, err
		default:
			// No se puede saber si se aplicó. Se conserva el archivo nuevo: borrarlo
			// podría dejar a la base apuntando a un archivo inexistente. Si sobra, el
			// próximo cambio de la foto lo elimina.
			return Identity{}, err
		}
	}
	s.avatars.Prune(userID, version.UnixMicro(), kind.ext) // deja solo la versión vigente
	return identityOf(user), nil
}

// nextAvatarVersion elige la versión de la foto nueva: el instante actual con
// precisión de microsegundos (la de PostgreSQL), siempre posterior a la anterior
// para que ningún nombre se repita.
func nextAvatarVersion(previous *time.Time) time.Time {
	version := time.Now().UTC().Truncate(time.Microsecond)
	if previous != nil && !version.After(*previous) {
		version = previous.UTC().Add(time.Microsecond)
	}
	return version
}

// RemoveAvatar elimina la foto y vuelve al avatar predeterminado. Idempotente. La
// base se actualiza primero: si falla, el archivo sigue ahí y la foto sigue
// disponible; el archivo se borra solo después de confirmarse.
func (s *Service) RemoveAvatar(ctx context.Context, userID uuid.UUID) (Identity, error) {
	defer s.avatarLocks.lock(userID)()

	user, err := s.users.ClearAvatar(ctx, userID)
	if err != nil {
		return Identity{}, err
	}
	s.avatars.Prune(userID, 0, "")
	return identityOf(user), nil
}

// Avatar es la foto lista para servirse.
type Avatar struct {
	Data        []byte
	ContentType string
	UpdatedAt   time.Time
}

// GetAvatar devuelve la foto del propio usuario, o ErrNoAvatar. No toma el candado:
// si un reemplazo confirma y borra la versión que se iba a leer justo entre la
// consulta y la lectura, se vuelve a consultar (la base ya apunta a la nueva).
func (s *Service) GetAvatar(ctx context.Context, userID uuid.UUID) (Avatar, error) {
	const attempts = 3
	for attempt := 1; ; attempt++ {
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
		data, err := s.avatars.Read(userID, user.AvatarUpdatedAt.UnixMicro(), ext)
		if errors.Is(err, ErrNoAvatar) && attempt < attempts {
			continue
		}
		if err != nil {
			return Avatar{}, err
		}
		return Avatar{Data: data, ContentType: *user.AvatarContentType, UpdatedAt: *user.AvatarUpdatedAt}, nil
	}
}

// userLocks da un candado por usuario. Serializa las operaciones que cambian la
// foto de UN mismo usuario sin bloquear a los demás. Los candados se liberan cuando
// nadie los usa, así que el mapa no crece con la cantidad de usuarios.
//
// Alcance: es un candado de proceso. Vale mientras haya una sola instancia de la
// API (la arquitectura actual). Con varias instancias haría falta un candado en la
// base (por ejemplo, un advisory lock de PostgreSQL).
type userLocks struct {
	mu      sync.Mutex
	entries map[uuid.UUID]*userLock
}

type userLock struct {
	mu   sync.Mutex
	refs int
}

// lock toma el candado del usuario y devuelve la función que lo libera:
//
//	defer locks.lock(id)()
func (l *userLocks) lock(id uuid.UUID) (unlock func()) {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[uuid.UUID]*userLock)
	}
	entry := l.entries[id]
	if entry == nil {
		entry = &userLock{}
		l.entries[id] = entry
	}
	entry.refs++
	l.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		l.mu.Lock()
		if entry.refs--; entry.refs == 0 {
			delete(l.entries, id)
		}
		l.mu.Unlock()
	}
}
