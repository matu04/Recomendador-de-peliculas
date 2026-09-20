package users

import (
	"time"

	"github.com/google/uuid"
)

type User struct {
	ID           uuid.UUID
	Username     string
	PasswordHash string
	CreatedAt    time.Time

	// DisplayName es el nombre visible elegido por el usuario; nil si no configuró
	// uno. Es independiente de Username, que solo sirve para iniciar sesión.
	DisplayName *string
	// AvatarContentType y AvatarUpdatedAt describen la foto de perfil (ambos nil
	// si no hay). Los bytes no se guardan aquí, ver internal/profile.
	AvatarContentType *string
	AvatarUpdatedAt   *time.Time
}

// VisibleName es el nombre que se muestra: el nombre visible si existe y, si no,
// el username.
func (u User) VisibleName() string {
	if u.DisplayName != nil && *u.DisplayName != "" {
		return *u.DisplayName
	}
	return u.Username
}

// HasAvatar indica si el usuario tiene una foto de perfil.
func (u User) HasAvatar() bool {
	return u.AvatarContentType != nil
}
