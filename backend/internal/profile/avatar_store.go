package profile

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// AvatarStore guarda las fotos de perfil en un directorio local (un volumen de
// Docker en producción). Reglas de seguridad:
//
//   - El nombre del archivo es <uuid del usuario>.<ext>: el UUID sale del token y
//     la extensión de una tabla cerrada. Nada que escriba el usuario llega a la ruta.
//   - Cada usuario tiene como mucho un archivo: al reemplazar o eliminar no quedan
//     copias viejas.
//   - Permisos 0700 en el directorio y 0600 en los archivos.
type AvatarStore struct {
	dir string
}

// NewAvatarStore crea el directorio si no existe y verifica que se pueda escribir.
func NewAvatarStore(dir string) (*AvatarStore, error) {
	if dir == "" {
		return nil, errors.New("directorio de fotos vacío")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creando el directorio de fotos: %w", err)
	}
	// MkdirAll no cambia los permisos de un directorio que ya existe (por ejemplo el
	// que crea la imagen de Docker): se dejan en 0700 igualmente.
	if err := os.Chmod(dir, 0o700); err != nil {
		log.Printf("no se pudieron ajustar los permisos del directorio de fotos: %v", err)
	}
	probe, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return nil, fmt.Errorf("el directorio de fotos no es escribible: %w", err)
	}
	probe.Close()
	os.Remove(probe.Name())
	return &AvatarStore{dir: dir}, nil
}

func (s *AvatarStore) path(userID uuid.UUID, ext string) string {
	return filepath.Join(s.dir, userID.String()+"."+ext)
}

// Save escribe la foto de forma atómica (archivo temporal + rename): un lector
// nunca ve un archivo a medias ni se pierde la foto anterior si falla la escritura.
func (s *AvatarStore) Save(userID uuid.UUID, ext string, data []byte) error {
	tmp, err := os.CreateTemp(s.dir, ".upload-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { os.Remove(tmpName) }

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, s.path(userID, ext)); err != nil {
		cleanup()
		return err
	}
	return nil
}

// Read devuelve los bytes de la foto, o ErrNoAvatar si el archivo no existe.
func (s *AvatarStore) Read(userID uuid.UUID, ext string) ([]byte, error) {
	data, err := os.ReadFile(s.path(userID, ext))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoAvatar
	}
	return data, err
}

// Delete elimina el archivo de un formato concreto. Idempotente.
func (s *AvatarStore) Delete(userID uuid.UUID, ext string) {
	if err := os.Remove(s.path(userID, ext)); err != nil && !errors.Is(err, os.ErrNotExist) {
		// El archivo no se sirve (la base ya no lo referencia); solo se avisa.
		log.Printf("no se pudo eliminar una foto de perfil antigua: %v", err)
	}
}

// Prune elimina las fotos del usuario en todos los formatos salvo keepExt (vacía =
// todas). Así, tras un reemplazo o una baja no queda ninguna copia vieja.
func (s *AvatarStore) Prune(userID uuid.UUID, keepExt string) {
	for _, kind := range avatarKinds {
		if kind.ext != keepExt {
			s.Delete(userID, kind.ext)
		}
	}
}
