package profile

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// ErrAvatarVersionExists indica que ya existe un archivo de esa versión: el
// almacenamiento nunca sobrescribe una foto.
var ErrAvatarVersionExists = errors.New("ya existe un archivo de esa versión de la foto")

// AvatarStore guarda las fotos de perfil en un directorio local (un volumen de
// Docker en producción).
//
// Diseño: cada versión de la foto es un archivo NUEVO,
//
//	<dir>/<uuid del usuario>/<versión>.<jpg|png>
//
// donde la versión es el instante (en microsegundos) que PostgreSQL guarda como
// avatar_updated_at. Como un reemplazo nunca escribe sobre el archivo anterior, la
// foto vigente sigue intacta hasta que la base confirma el cambio; recién entonces
// el Service borra las versiones viejas (Prune). Reglas de seguridad:
//
//   - Ninguna parte de la ruta la escribe el usuario: el UUID sale del token, la
//     versión de un reloj del servidor y la extensión de una tabla cerrada.
//   - Cada usuario tiene su propio subdirectorio.
//   - Permisos 0700 en los directorios y 0600 en los archivos.
//   - Los archivos temporales (.upload-*) se borran al terminar cada escritura y,
//     si el proceso murió a mitad, al arrancar.
//
// Compatibilidad: las versiones anteriores guardaban <dir>/<uuid>.<ext>. Read los
// sigue encontrando y Prune los elimina en el primer cambio de la foto.
type AvatarStore struct {
	dir string
}

const tempPrefix = ".upload-"

// NewAvatarStore crea el directorio si no existe, verifica que se pueda escribir y
// elimina los temporales que haya dejado un proceso interrumpido.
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
	probe, err := os.CreateTemp(dir, tempPrefix+"probe-")
	if err != nil {
		return nil, fmt.Errorf("el directorio de fotos no es escribible: %w", err)
	}
	probe.Close()
	os.Remove(probe.Name())

	store := &AvatarStore{dir: dir}
	store.sweepTemporaries()
	return store, nil
}

// sweepTemporaries borra los temporales huérfanos. Al arrancar no hay ninguna
// escritura en curso, así que todos lo son.
func (s *AvatarStore) sweepTemporaries() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), tempPrefix) {
			if err := os.Remove(filepath.Join(s.dir, e.Name())); err != nil {
				log.Printf("no se pudo eliminar un temporal de fotos: %v", err)
			}
		}
	}
}

func (s *AvatarStore) userDir(userID uuid.UUID) string {
	return filepath.Join(s.dir, userID.String())
}

func (s *AvatarStore) path(userID uuid.UUID, version int64, ext string) string {
	return filepath.Join(s.userDir(userID), strconv.FormatInt(version, 10)+"."+ext)
}

// legacyPath es la ubicación que usaban las versiones anteriores.
func (s *AvatarStore) legacyPath(userID uuid.UUID, ext string) string {
	return filepath.Join(s.dir, userID.String()+"."+ext)
}

// Save escribe una versión NUEVA de la foto. Nunca sobrescribe: si el archivo ya
// existe devuelve ErrAvatarVersionExists. La escritura es atómica (temporal +
// rename): un lector nunca ve un archivo a medias y un fallo no deja restos.
func (s *AvatarStore) Save(userID uuid.UUID, version int64, ext string, data []byte) error {
	final := s.path(userID, version, ext)
	if _, err := os.Lstat(final); err == nil {
		return ErrAvatarVersionExists
	}
	if err := os.MkdirAll(s.userDir(userID), 0o700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(s.dir, tempPrefix)
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	fail := func(err error) error {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		return fail(err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, final); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// Read devuelve los bytes de la versión indicada o, si no existe, del archivo con
// el nombre antiguo. ErrNoAvatar si no hay ninguno.
func (s *AvatarStore) Read(userID uuid.UUID, version int64, ext string) ([]byte, error) {
	data, err := os.ReadFile(s.path(userID, version, ext))
	if errors.Is(err, os.ErrNotExist) {
		data, err = os.ReadFile(s.legacyPath(userID, ext))
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoAvatar
	}
	return data, err
}

// Delete elimina una versión concreta (deshacer una escritura cuyo cambio en la
// base no se confirmó). Idempotente.
func (s *AvatarStore) Delete(userID uuid.UUID, version int64, ext string) {
	s.remove(s.path(userID, version, ext))
	os.Remove(s.userDir(userID)) // solo si quedó vacío
}

// Prune elimina todo lo que el usuario tenga guardado salvo la versión (keepVersion,
// keepExt) y los archivos con el nombre antiguo. Con keepExt vacío elimina todo,
// incluido el subdirectorio. Es idempotente y solo toca archivos de ese usuario.
func (s *AvatarStore) Prune(userID uuid.UUID, keepVersion int64, keepExt string) {
	for _, kind := range avatarKinds {
		s.remove(s.legacyPath(userID, kind.ext))
	}
	if keepExt == "" {
		if err := os.RemoveAll(s.userDir(userID)); err != nil {
			log.Printf("no se pudo eliminar el directorio de fotos de un usuario: %v", err)
		}
		return
	}
	keep := strconv.FormatInt(keepVersion, 10) + "." + keepExt
	entries, err := os.ReadDir(s.userDir(userID))
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Name() != keep {
			s.remove(filepath.Join(s.userDir(userID), e.Name()))
		}
	}
}

func (s *AvatarStore) remove(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		// El archivo no se sirve (la base ya no lo referencia); solo se avisa.
		log.Printf("no se pudo eliminar una foto de perfil antigua: %v", err)
	}
}
