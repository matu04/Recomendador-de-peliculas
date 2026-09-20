package profile

import (
	"bytes"
	"errors"
	"image"
	_ "image/jpeg" // registran los decodificadores que usa image.DecodeConfig
	_ "image/png"
	"net/http"
)

const (
	// MaxAvatarBytes es el tamaño máximo de una foto de perfil (2 MiB).
	MaxAvatarBytes = 2 << 20
	// maxAvatarPixels acota las dimensiones (aprox. 4000×4000): una imagen chica en
	// bytes pero enorme en píxeles es una "bomba de descompresión" para quien la
	// abra.
	maxAvatarPixels = 16_000_000
)

var (
	// ErrAvatarTooLarge: la foto supera MaxAvatarBytes.
	ErrAvatarTooLarge = errors.New("la foto supera el tamaño máximo de 2 MB")
	// ErrInvalidAvatar: no es una imagen JPEG o PNG válida.
	ErrInvalidAvatar = errors.New("la foto debe ser una imagen JPEG o PNG válida")
	// ErrNoAvatar: el usuario no tiene foto de perfil.
	ErrNoAvatar = errors.New("el usuario no tiene foto de perfil")
)

// avatarKind describe un formato aceptado. La extensión es la que se usa en disco
// y sale de esta tabla: jamás del nombre de archivo ni del Content-Type que envía
// el cliente.
type avatarKind struct {
	contentType string
	ext         string
}

var avatarKinds = map[string]avatarKind{
	"image/jpeg": {"image/jpeg", "jpg"},
	"image/png":  {"image/png", "png"},
}

// avatarExtFor devuelve la extensión de un content type guardado en la base.
func avatarExtFor(contentType string) (string, bool) {
	kind, ok := avatarKinds[contentType]
	return kind.ext, ok
}

// detectAvatar determina el tipo REAL de los bytes por su contenido (firma del
// archivo), ignorando lo que declare el cliente, y valida la imagen: solo JPEG y
// PNG, que además se leen con el decodificador estándar (cabecera y dimensiones).
// Cualquier otro formato (WebP, GIF, SVG...) se rechaza.
func detectAvatar(data []byte) (avatarKind, error) {
	if len(data) > MaxAvatarBytes {
		return avatarKind{}, ErrAvatarTooLarge
	}
	if len(data) == 0 {
		return avatarKind{}, ErrInvalidAvatar
	}
	kind, ok := avatarKinds[http.DetectContentType(data)]
	if !ok {
		return avatarKind{}, ErrInvalidAvatar
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width*config.Height > maxAvatarPixels {
		return avatarKind{}, ErrInvalidAvatar
	}
	return kind, nil
}
