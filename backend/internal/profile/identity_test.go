package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"backend/internal/auth"
	"backend/internal/users"
)

// ---- imágenes de prueba ----

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func jpegBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// webpBytes es una firma RIFF/WEBP mínima: WebP ya no es un formato admitido.
func webpBytes() []byte {
	return append([]byte("RIFF\x1a\x00\x00\x00WEBPVP8 "), make([]byte, 32)...)
}

// ---- nombre visible ----

func TestNormalizeDisplayName(t *testing.T) {
	str := func(s string) *string { return &s }
	cases := []struct {
		name    string
		in      *string
		want    *string
		wantErr bool
	}{
		{"nil quita el nombre", nil, nil, false},
		{"vacío quita el nombre", str(""), nil, false},
		{"solo espacios quita el nombre", str("     "), nil, false},
		{"tabulador es un carácter de control", str("a\tb"), nil, true},
		{"normal", str("Mateo Sepich"), str("Mateo Sepich"), false},
		{"recorta y colapsa espacios", str("  Mateo   S.  "), str("Mateo S."), false},
		{"acentos, ñ y emoji", str("Ñandú Café 🎬"), str("Ñandú Café 🎬"), false},
		{"exactamente 40", str(strings.Repeat("a", 40)), str(strings.Repeat("a", 40)), false},
		{"41 es demasiado", str(strings.Repeat("a", 41)), nil, true},
		{"40 runas multibyte se aceptan", str(strings.Repeat("ñ", 40)), str(strings.Repeat("ñ", 40)), false},
		{"salto de línea", str("a\nb"), nil, true},
		{"carácter de control", str("a\x00b"), nil, true},
		{"cero ancho (invisible)", str("a​b"), nil, true},
		{"anulación bidi", str("a‮b"), nil, true},
		{"UTF-8 inválido", str("a\xffb"), nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := normalizeDisplayName(c.in)
			if (err != nil) != c.wantErr {
				t.Fatalf("error esperado=%v, fue %v", c.wantErr, err)
			}
			if c.wantErr {
				if !errors.Is(err, ErrInvalidDisplayName) {
					t.Fatalf("debe ser ErrInvalidDisplayName: %v", err)
				}
				return
			}
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Fatalf("esperado %v, fue %v", deref(c.want), deref(got))
			}
		})
	}
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// ---- validación de fotos ----

func TestDetectAvatar_AcceptsRealImages(t *testing.T) {
	cases := map[string]struct {
		data []byte
		want string
	}{
		"png":  {pngBytes(t, 4, 4), "image/png"},
		"jpeg": {jpegBytes(t), "image/jpeg"},
	}
	for name, c := range cases {
		kind, err := detectAvatar(c.data)
		if err != nil || kind.contentType != c.want {
			t.Errorf("%s: esperado %s, fue %v (%v)", name, c.want, kind, err)
		}
	}
}

func TestDetectAvatar_RejectsInvalidFiles(t *testing.T) {
	var gifBuf bytes.Buffer
	gif.Encode(&gifBuf, image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black}), nil)

	cases := map[string][]byte{
		"vacío":                     {},
		"texto plano":               []byte("no soy una imagen"),
		"HTML disfrazado":           []byte("<html><script>alert(1)</script></html>"),
		"SVG":                       []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>1</script></svg>`),
		"GIF (formato no admitido)": gifBuf.Bytes(),
		"PNG truncado (solo firma)": []byte("\x89PNG\r\n\x1a\n"),
		"JPEG truncado":             {0xFF, 0xD8, 0xFF, 0xE0, 0x00},
		"ejecutable":                []byte("MZ\x90\x00\x03\x00\x00\x00"),
		"WebP (ya no se admite)":    webpBytes(),
	}
	for name, data := range cases {
		if _, err := detectAvatar(data); !errors.Is(err, ErrInvalidAvatar) {
			t.Errorf("%s: esperado ErrInvalidAvatar, fue %v", name, err)
		}
	}
}

func TestDetectAvatar_RejectsTooLargeInBytesAndInPixels(t *testing.T) {
	big := append(pngBytes(t, 4, 4), make([]byte, MaxAvatarBytes)...)
	if _, err := detectAvatar(big); !errors.Is(err, ErrAvatarTooLarge) {
		t.Errorf("más de 2 MiB: %v", err)
	}
	// Pocos bytes pero 5000×5000 píxeles: bomba de descompresión.
	if _, err := detectAvatar(pngBytes(t, 5000, 5000)); !errors.Is(err, ErrInvalidAvatar) {
		t.Errorf("imagen enorme en píxeles: %v", err)
	}
	// Justo en el límite de bytes es válido.
	exact := pngBytes(t, 4, 4)
	exact = append(exact, make([]byte, MaxAvatarBytes-len(exact))...)
	if _, err := detectAvatar(exact); err != nil {
		t.Errorf("exactamente 2 MiB debe aceptarse: %v", err)
	}
}

// ---- almacenamiento ----

// userFiles lista los archivos de un usuario (rutas relativas al directorio base),
// más los temporales sueltos: es todo lo que hay en el "volumen".
func allFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

func TestAvatarStore_SaveNeverOverwritesAndReadsBack(t *testing.T) {
	dir := t.TempDir()
	store, err := NewAvatarStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.New()

	if err := store.Save(user, 100, "png", []byte("uno")); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(user, 100, "png", []byte("otro")); !errors.Is(err, ErrAvatarVersionExists) {
		t.Fatalf("no debe sobrescribir una versión existente: %v", err)
	}
	if got, err := store.Read(user, 100, "png"); err != nil || string(got) != "uno" {
		t.Fatalf("el contenido original debe intacto: %q %v", got, err)
	}
	// Una versión nueva del mismo formato convive con la anterior hasta el Prune.
	if err := store.Save(user, 101, "png", []byte("dos")); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.Read(user, 100, "png"); string(got) != "uno" {
		t.Fatalf("guardar la versión nueva no debe tocar la anterior: %q", got)
	}
	if got, _ := store.Read(user, 101, "png"); string(got) != "dos" {
		t.Fatalf("versión nueva: %q", got)
	}
}

func TestAvatarStore_PruneKeepsOnlyTheCurrentVersion(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewAvatarStore(dir)
	user, other := uuid.New(), uuid.New()
	store.Save(user, 1, "png", []byte("a"))
	store.Save(user, 2, "png", []byte("b"))
	store.Save(user, 3, "jpg", []byte("c"))
	store.Save(other, 1, "png", []byte("ajeno"))
	os.WriteFile(filepath.Join(dir, user.String()+".png"), []byte("antiguo"), 0o600) // nombre antiguo

	store.Prune(user, 3, "jpg")

	want := []string{filepath.Join(other.String(), "1.png"), filepath.Join(user.String(), "3.jpg")}
	got := allFiles(t, dir)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("debe quedar solo la versión vigente y el archivo de otro usuario:\n got %v\nwant %v", got, want)
	}
	// Prune total: sin archivos ni subdirectorio; el otro usuario no se toca.
	store.Prune(user, 0, "")
	store.Prune(user, 0, "") // idempotente
	if got := allFiles(t, dir); len(got) != 1 || got[0] != filepath.Join(other.String(), "1.png") {
		t.Fatalf("la baja solo afecta al usuario: %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, user.String())); !os.IsNotExist(err) {
		t.Fatalf("el subdirectorio del usuario debe desaparecer: %v", err)
	}
}

func TestAvatarStore_DeleteRemovesOnlyThatVersion(t *testing.T) {
	store, _ := NewAvatarStore(t.TempDir())
	user := uuid.New()
	store.Save(user, 1, "png", []byte("a"))
	store.Save(user, 2, "png", []byte("b"))
	store.Delete(user, 2, "png")
	store.Delete(user, 2, "png") // idempotente
	if _, err := store.Read(user, 2, "png"); !errors.Is(err, ErrNoAvatar) {
		t.Fatalf("la versión borrada no debe existir: %v", err)
	}
	if got, _ := store.Read(user, 1, "png"); string(got) != "a" {
		t.Fatalf("la otra versión debe seguir: %q", got)
	}
}

func TestAvatarStore_ReadsTheLegacyFileName(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewAvatarStore(dir)
	user := uuid.New()
	os.WriteFile(filepath.Join(dir, user.String()+".jpg"), []byte("antigua"), 0o600)
	if got, err := store.Read(user, 12345, "jpg"); err != nil || string(got) != "antigua" {
		t.Fatalf("debe encontrar el archivo con el nombre antiguo: %q %v", got, err)
	}
}

func TestAvatarStore_FilesArePrivateAndNamedByServerValuesOnly(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewAvatarStore(dir)
	user := uuid.New()
	store.Save(user, 42, "png", []byte("x"))

	file := filepath.Join(dir, user.String(), "42.png")
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("archivo 0600: %v %v", info, err)
	}
	if info, _ := os.Stat(filepath.Dir(file)); info.Mode().Perm() != 0o700 {
		t.Fatalf("directorio del usuario 0700: %v", info.Mode().Perm())
	}
	for _, f := range allFiles(t, dir) {
		if strings.Contains(f, tempPrefix) {
			t.Fatalf("temporal olvidado: %s", f)
		}
	}
}

func TestNewAvatarStore_SweepsLeftoverTemporariesAtStartup(t *testing.T) {
	dir := t.TempDir()
	user := uuid.New()
	os.MkdirAll(filepath.Join(dir, user.String()), 0o700)
	os.WriteFile(filepath.Join(dir, ".upload-1234"), []byte("a medias"), 0o600)     // proceso interrumpido
	os.WriteFile(filepath.Join(dir, user.String(), "7.png"), []byte("foto"), 0o600) // foto legítima

	if _, err := NewAvatarStore(dir); err != nil {
		t.Fatal(err)
	}
	got := allFiles(t, dir)
	if len(got) != 1 || got[0] != filepath.Join(user.String(), "7.png") {
		t.Fatalf("solo debe sobrevivir la foto legítima: %v", got)
	}
}

func TestNewAvatarStore_CreatesTheDirectoryAndRejectsEmptyPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	if _, err := NewAvatarStore(dir); err != nil {
		t.Fatalf("debe crear el directorio: %v", err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("directorio 0700: %v %v", info, err)
	}
	// Un directorio que ya existía con permisos amplios se restringe.
	open := t.TempDir()
	os.Chmod(open, 0o755)
	if _, err := NewAvatarStore(open); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(open); info.Mode().Perm() != 0o700 {
		t.Fatalf("el directorio existente debe quedar en 0700: %v", info.Mode().Perm())
	}
	if _, err := NewAvatarStore(""); err == nil {
		t.Fatal("una ruta vacía debe rechazarse")
	}
}

// ---- servicio ----

func avatarService(t *testing.T, user users.User) (*Service, *fakeUsers, *AvatarStore, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := NewAvatarStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeUsers{user: user}
	return NewService(fake, &fakeStore{}, &fakeFavorites{}, 5).WithAvatars(store), fake, store, dir
}

// servedBytes devuelve los bytes que hoy se sirven para el usuario.
func servedBytes(t *testing.T, svc *Service, user uuid.UUID) []byte {
	t.Helper()
	avatar, err := svc.GetAvatar(context.Background(), user)
	if err != nil {
		t.Fatalf("la foto debe estar disponible: %v", err)
	}
	return avatar.Data
}

func TestService_DisplayName_FallbackAndUpdate(t *testing.T) {
	svc, fake, _, _ := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()

	me, _ := svc.Me(ctx, user)
	if me.DisplayName != "mateo" {
		t.Fatalf("sin nombre visible se usa el username: %q", me.DisplayName)
	}

	name := "  Mateo  Sepich "
	identity, err := svc.UpdateDisplayName(ctx, user, &name)
	if err != nil || identity.DisplayName != "Mateo Sepich" || identity.Username != "mateo" {
		t.Fatalf("actualización: %+v %v", identity, err)
	}
	if fake.stored().Username != "mateo" {
		t.Fatalf("el username de autenticación no debe cambiar")
	}

	empty := ""
	identity, _ = svc.UpdateDisplayName(ctx, user, &empty)
	if identity.DisplayName != "mateo" || fake.stored().DisplayName != nil {
		t.Fatalf("un nombre vacío vuelve al username: %+v", identity)
	}

	bad := strings.Repeat("x", 41)
	if _, err := svc.UpdateDisplayName(ctx, user, &bad); !errors.Is(err, ErrInvalidDisplayName) {
		t.Fatalf("41 caracteres: %v", err)
	}
}

func TestService_Avatar_UploadReplaceAcrossFormatsAndRemove(t *testing.T) {
	svc, _, _, dir := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()

	if _, err := svc.GetAvatar(ctx, user); !errors.Is(err, ErrNoAvatar) {
		t.Fatalf("sin foto: %v", err)
	}
	identity, err := svc.SetAvatar(ctx, user, pngBytes(t, 4, 4))
	if err != nil || !identity.HasAvatar {
		t.Fatalf("subida: %+v %v", identity, err)
	}
	avatar, err := svc.GetAvatar(ctx, user)
	if err != nil || avatar.ContentType != "image/png" || !bytes.Equal(avatar.Data, pngBytes(t, 4, 4)) {
		t.Fatalf("lectura: %v", err)
	}

	// Reemplazo por un JPEG: el PNG viejo desaparece del disco.
	if _, err := svc.SetAvatar(ctx, user, jpegBytes(t)); err != nil {
		t.Fatal(err)
	}
	if got := allFiles(t, dir); len(got) != 1 || filepath.Ext(got[0]) != ".jpg" {
		t.Fatalf("debe quedar solo el jpg: %v", got)
	}
	if !bytes.Equal(servedBytes(t, svc, user), jpegBytes(t)) {
		t.Fatal("se debe servir el JPEG")
	}

	identity, err = svc.RemoveAvatar(ctx, user)
	if err != nil || identity.HasAvatar {
		t.Fatalf("baja: %+v %v", identity, err)
	}
	if got := allFiles(t, dir); len(got) != 0 {
		t.Fatalf("la baja debe borrar todo: %v", got)
	}
	if _, err := svc.RemoveAvatar(ctx, user); err != nil {
		t.Fatalf("la baja es idempotente: %v", err)
	}
}

// El fallo original: mismo formato + PostgreSQL falla.
func TestService_SameFormatReplace_DatabaseFailureKeepsThePreviousPhoto(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()
	original := pngBytes(t, 4, 4)
	if _, err := svc.SetAvatar(ctx, user, original); err != nil {
		t.Fatal(err)
	}
	before := allFiles(t, dir)

	fake.setAvatarErr = errors.New("postgres caído")
	if _, err := svc.SetAvatar(ctx, user, pngBytes(t, 9, 9)); err == nil {
		t.Fatal("debe propagar el error de la base")
	}
	fake.setAvatarErr = nil

	if !bytes.Equal(servedBytes(t, svc, user), original) {
		t.Fatal("la foto anterior debe seguir disponible y sin cambios")
	}
	if got := allFiles(t, dir); !slices.Equal(got, before) {
		t.Fatalf("no deben quedar archivos nuevos, temporales ni obsoletos:\n antes   %v\n después %v", before, got)
	}

	// Y el sistema sigue siendo utilizable: el siguiente reemplazo sí funciona.
	next := pngBytes(t, 7, 7)
	if _, err := svc.SetAvatar(ctx, user, next); err != nil || !bytes.Equal(servedBytes(t, svc, user), next) {
		t.Fatalf("un reemplazo posterior debe funcionar: %v", err)
	}
	if got := allFiles(t, dir); len(got) != 1 {
		t.Fatalf("debe quedar un solo archivo: %v", got)
	}
}

func TestService_DifferentFormatReplace_DatabaseFailureKeepsThePreviousPhoto(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()
	original := pngBytes(t, 4, 4)
	svc.SetAvatar(ctx, user, original)
	before := allFiles(t, dir)

	fake.setAvatarErr = errors.New("postgres caído")
	if _, err := svc.SetAvatar(ctx, user, jpegBytes(t)); err == nil {
		t.Fatal("debe propagar el error de la base")
	}
	if !bytes.Equal(servedBytes(t, svc, user), original) || !slices.Equal(allFiles(t, dir), before) {
		t.Fatalf("la foto y el volumen deben quedar como estaban: %v", allFiles(t, dir))
	}
}

func TestService_FirstUpload_DatabaseFailureLeavesNothing(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	fake.setAvatarErr = errors.New("postgres caído")
	if _, err := svc.SetAvatar(context.Background(), uuid.New(), pngBytes(t, 4, 4)); err == nil {
		t.Fatal("debe propagar el error de la base")
	}
	if got := allFiles(t, dir); len(got) != 0 {
		t.Fatalf("una primera subida fallida no debe dejar archivos: %v", got)
	}
}

func TestService_Remove_DatabaseFailureKeepsThePhoto(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()
	original := pngBytes(t, 4, 4)
	svc.SetAvatar(ctx, user, original)
	before := allFiles(t, dir)

	fake.clearErr = errors.New("postgres caído")
	if _, err := svc.RemoveAvatar(ctx, user); err == nil {
		t.Fatal("debe propagar el error de la base")
	}
	if !bytes.Equal(servedBytes(t, svc, user), original) || !slices.Equal(allFiles(t, dir), before) {
		t.Fatal("si la base falla, la foto debe seguir disponible")
	}
}

// PostgreSQL aplicó el cambio pero devolvió error (se cortó al responder): no se
// debe borrar el archivo que la base ahora referencia.
func TestService_AmbiguousDatabaseError_NeverDeletesTheReferencedFile(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()
	svc.SetAvatar(ctx, user, pngBytes(t, 4, 4))

	fake.setAvatarAppliedThenErr = errors.New("conexión cortada al responder")
	replacement := pngBytes(t, 8, 8)
	if _, err := svc.SetAvatar(ctx, user, replacement); err != nil {
		t.Fatalf("el cambio sí se aplicó: se toma como éxito: %v", err)
	}
	fake.setAvatarAppliedThenErr = nil
	if !bytes.Equal(servedBytes(t, svc, user), replacement) {
		t.Fatal("la base referencia la foto nueva y debe estar disponible")
	}
	if got := allFiles(t, dir); len(got) != 1 {
		t.Fatalf("debe quedar solo la vigente: %v", got)
	}
}

// PostgreSQL falla y además no se puede consultar el estado real: se prefiere
// conservar el archivo nuevo antes que arriesgar una referencia rota.
func TestService_UnknownOutcome_KeepsTheNewFileAndTheNextChangeCleansUp(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()
	original := pngBytes(t, 4, 4)
	svc.SetAvatar(ctx, user, original)

	fake.setAvatarErr = errors.New("postgres caído")
	fake.failFindAfterSetAvatar = true
	if _, err := svc.SetAvatar(ctx, user, pngBytes(t, 6, 6)); err == nil {
		t.Fatal("debe propagar el error")
	}
	fake.setAvatarErr, fake.failFindAfterSetAvatar, fake.setAvatarFailed = nil, false, false

	if !bytes.Equal(servedBytes(t, svc, user), original) {
		t.Fatal("la foto anterior debe seguir disponible")
	}
	if len(allFiles(t, dir)) != 2 {
		t.Fatalf("se conserva el archivo nuevo por prudencia: %v", allFiles(t, dir))
	}
	if _, err := svc.SetAvatar(ctx, user, pngBytes(t, 5, 5)); err != nil {
		t.Fatal(err)
	}
	if got := allFiles(t, dir); len(got) != 1 {
		t.Fatalf("el siguiente cambio elimina lo obsoleto: %v", got)
	}
}

func TestService_LegacyFileIsServedAndCleanedOnTheFirstChange(t *testing.T) {
	ct, updated := "image/png", time.Now().UTC().Truncate(time.Microsecond)
	svc, _, _, dir := avatarService(t, users.User{Username: "mateo", AvatarContentType: &ct, AvatarUpdatedAt: &updated})
	user := uuid.New()
	legacy := pngBytes(t, 3, 3)
	os.WriteFile(filepath.Join(dir, user.String()+".png"), legacy, 0o600) // formato de la versión anterior

	if !bytes.Equal(servedBytes(t, svc, user), legacy) {
		t.Fatal("una foto guardada con el nombre antiguo debe seguir sirviéndose")
	}
	next := pngBytes(t, 5, 5)
	if _, err := svc.SetAvatar(context.Background(), user, next); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(servedBytes(t, svc, user), next) {
		t.Fatal("se sirve la nueva")
	}
	for _, f := range allFiles(t, dir) {
		if f == user.String()+".png" {
			t.Fatalf("el archivo con el nombre antiguo debe eliminarse: %v", allFiles(t, dir))
		}
	}
}

func TestService_GetAvatar_MissingFileIsTreatedAsNoAvatar(t *testing.T) {
	ct, now := "image/png", time.Now()
	svc, _, _, _ := avatarService(t, users.User{Username: "mateo", AvatarContentType: &ct, AvatarUpdatedAt: &now})
	if _, err := svc.GetAvatar(context.Background(), uuid.New()); !errors.Is(err, ErrNoAvatar) {
		t.Fatalf("la base apunta a un archivo inexistente: %v", err)
	}
}

func TestService_SetAvatar_InvalidFileChangesNothing(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	if _, err := svc.SetAvatar(context.Background(), uuid.New(), []byte("texto")); !errors.Is(err, ErrInvalidAvatar) {
		t.Fatalf("esperado ErrInvalidAvatar: %v", err)
	}
	if fake.stored().AvatarContentType != nil || len(allFiles(t, dir)) != 0 {
		t.Fatal("un archivo inválido no debe dejar rastro")
	}
}

func TestNextAvatarVersion_IsStrictlyIncreasing(t *testing.T) {
	future := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	if got := nextAvatarVersion(&future); !got.After(future) {
		t.Fatalf("debe superar a la anterior aunque el reloj vaya atrasado: %v", got)
	}
	if got := nextAvatarVersion(nil); got.IsZero() || got.Nanosecond()%1000 != 0 {
		t.Fatalf("microsegundos: %v", got)
	}
}

// ---- concurrencia ----

// consistent verifica el invariante central: lo que la base referencia existe en
// disco, es EXACTAMENTE una de las imágenes subidas, y no hay nada más.
func assertConsistent(t *testing.T, svc *Service, fake *fakeUsers, dir string, user uuid.UUID, uploaded [][]byte) {
	t.Helper()
	row := fake.stored()
	files := allFiles(t, dir)
	if row.AvatarContentType == nil {
		if len(files) != 0 {
			t.Fatalf("sin foto en la base no debe haber archivos: %v", files)
		}
		return
	}
	if len(files) != 1 {
		t.Fatalf("con foto debe haber exactamente un archivo: %v", files)
	}
	served := servedBytes(t, svc, user)
	for _, u := range uploaded {
		if bytes.Equal(served, u) {
			return
		}
	}
	t.Fatalf("lo servido no coincide con ninguna imagen subida (corrupción)")
}

func TestService_ConcurrentReplacesAndRemovesOfTheSameUser_LeaveAConsistentState(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	fake.delay = time.Millisecond // ensancha la ventana de carrera
	ctx := context.Background()
	user := uuid.New()

	var uploaded [][]byte
	for i := range 6 {
		uploaded = append(uploaded, pngBytes(t, 4+i, 4+i))
	}
	uploaded = append(uploaded, jpegBytes(t))

	var wg sync.WaitGroup
	for round := range 8 {
		for i, img := range uploaded {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := svc.SetAvatar(ctx, user, img); err != nil {
					t.Errorf("reemplazo: %v", err)
				}
			}()
			if (round+i)%5 == 0 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, err := svc.RemoveAvatar(ctx, user); err != nil {
						t.Errorf("baja: %v", err)
					}
				}()
			}
		}
	}
	wg.Wait()
	assertConsistent(t, svc, fake, dir, user, uploaded)

	// Tras el caos, un reemplazo y una baja normales siguen funcionando.
	last := pngBytes(t, 20, 20)
	if _, err := svc.SetAvatar(ctx, user, last); err != nil || !bytes.Equal(servedBytes(t, svc, user), last) {
		t.Fatalf("reemplazo posterior: %v", err)
	}
	svc.RemoveAvatar(ctx, user)
	assertConsistent(t, svc, fake, dir, user, nil)
}

func TestService_ConcurrentReplacesWithRandomDatabaseFailures_StayConsistent(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()
	var uploaded [][]byte
	for i := range 8 {
		uploaded = append(uploaded, pngBytes(t, 3+i, 3+i)) // todas del mismo formato: el caso original
	}
	// La base falla de forma intermitente, sin aplicar el cambio.
	flaky := &flakyUsers{fakeUsers: fake}
	svc.users = flaky

	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc.SetAvatar(ctx, user, uploaded[i%len(uploaded)])
		}()
	}
	wg.Wait()
	flaky.stopFailing()
	assertConsistent(t, svc, fake, dir, user, uploaded)
}

// flakyUsers hace fallar SetAvatar en llamadas alternas.
type flakyUsers struct {
	*fakeUsers
	mu    sync.Mutex
	calls int
	off   bool
}

func (f *flakyUsers) SetAvatar(ctx context.Context, id uuid.UUID, ct string, at time.Time) (users.User, error) {
	f.mu.Lock()
	f.calls++
	fail := !f.off && f.calls%2 == 0
	f.mu.Unlock()
	if fail {
		return users.User{}, errors.New("postgres intermitente")
	}
	return f.fakeUsers.SetAvatar(ctx, id, ct, at)
}

func (f *flakyUsers) stopFailing() { f.mu.Lock(); f.off = true; f.mu.Unlock() }

func TestService_ConcurrentReadersNeverSeeAMissingOrCorruptPhotoWhileItIsReplaced(t *testing.T) {
	svc, _, _, _ := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()
	var uploaded [][]byte
	for i := range 5 {
		uploaded = append(uploaded, pngBytes(t, 4+i, 4+i))
	}
	svc.SetAvatar(ctx, user, uploaded[0])

	stop := make(chan struct{})
	var readers sync.WaitGroup
	for range 4 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				avatar, err := svc.GetAvatar(ctx, user)
				if err != nil {
					t.Errorf("un lector no debe ver un error mientras se reemplaza: %v", err)
					return
				}
				found := false
				for _, u := range uploaded {
					found = found || bytes.Equal(avatar.Data, u)
				}
				if !found {
					t.Error("un lector recibió bytes que no son de ninguna versión")
					return
				}
			}
		}()
	}
	for i := range 60 {
		if _, err := svc.SetAvatar(ctx, user, uploaded[i%len(uploaded)]); err != nil {
			t.Errorf("reemplazo: %v", err)
		}
	}
	close(stop)
	readers.Wait()
}

func TestService_ConcurrentChangesOfDifferentUsersDoNotInterfere(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewAvatarStore(dir)
	fakes := map[uuid.UUID]*fakeUsers{}
	var svcs []*Service
	var ids []uuid.UUID
	var images [][]byte
	for i := range 6 {
		id := uuid.New()
		ids = append(ids, id)
		images = append(images, pngBytes(t, 4+i, 4+i))
		fake := &fakeUsers{user: users.User{Username: "u"}, delay: time.Millisecond}
		fakes[id] = fake
		svcs = append(svcs, NewService(fake, &fakeStore{}, &fakeFavorites{}, 5).WithAvatars(store)) // mismo volumen
	}

	var wg sync.WaitGroup
	for round := range 10 {
		for i := range ids {
			wg.Add(1)
			go func() {
				defer wg.Done()
				svcs[i].SetAvatar(context.Background(), ids[i], pngBytes(t, 30+round, 30+round))
				svcs[i].SetAvatar(context.Background(), ids[i], images[i])
			}()
		}
	}
	wg.Wait()

	for i, id := range ids {
		if got := servedBytes(t, svcs[i], id); !bytes.Equal(got, images[i]) && len(got) == 0 {
			t.Fatalf("usuario %d sin foto", i)
		}
	}
	// Un archivo por usuario, todos bajo su propio subdirectorio.
	files := allFiles(t, dir)
	if len(files) != len(ids) {
		t.Fatalf("un archivo por usuario: %v", files)
	}
	for _, f := range files {
		found := false
		for _, id := range ids {
			found = found || filepath.Dir(f) == id.String()
		}
		if !found {
			t.Fatalf("archivo fuera del subdirectorio de un usuario: %s", f)
		}
	}
	// Dar de baja a uno no afecta a los demás.
	svcs[0].RemoveAvatar(context.Background(), ids[0])
	if len(allFiles(t, dir)) != len(ids)-1 {
		t.Fatalf("la baja de un usuario solo elimina su archivo: %v", allFiles(t, dir))
	}
}

func TestUserLocks_SerializePerUserAndReleaseTheMap(t *testing.T) {
	var locks userLocks
	a, b := uuid.New(), uuid.New()

	var inside, maxInside int32
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer locks.lock(a)()
			mu.Lock()
			inside++
			maxInside = max(maxInside, inside)
			mu.Unlock()
			time.Sleep(time.Millisecond)
			mu.Lock()
			inside--
			mu.Unlock()
		}()
	}
	wg.Wait()
	if maxInside != 1 {
		t.Fatalf("dos operaciones del mismo usuario no deben solaparse (máx. %d)", maxInside)
	}

	// Usuarios distintos no se bloquean entre sí.
	unlockA := locks.lock(a)
	acquired := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished) // después de liberar el candado (los defer corren al revés)
		defer locks.lock(b)()
		close(acquired)
	}()
	select {
	case <-acquired:
	case <-time.After(5 * time.Second):
		t.Fatal("el candado de un usuario no debe bloquear a otro")
	}
	<-finished // el candado de b ya se liberó: sin esta espera la comprobación de abajo es una carrera
	unlockA()

	locks.mu.Lock()
	defer locks.mu.Unlock()
	if len(locks.entries) != 0 {
		t.Fatalf("el mapa de candados debe vaciarse: %d", len(locks.entries))
	}
}

// ---- handlers ----

func serveMux(svc *fakeService, method, path, body string, headers map[string]string, user uuid.UUID) *httptest.ResponseRecorder {
	requireAuth := auth.RequireAuth(testSecret)
	mux := http.NewServeMux()
	mux.Handle("PUT /api/v1/me/profile", requireAuth(PutProfileHandler(svc)))
	mux.Handle("GET /api/v1/me/avatar", requireAuth(GetAvatarHandler(svc)))
	mux.Handle("PUT /api/v1/me/avatar", requireAuth(PutAvatarHandler(svc)))
	mux.Handle("DELETE /api/v1/me/avatar", requireAuth(DeleteAvatarHandler(svc)))

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != uuid.Nil {
		token, _, _ := auth.GenerateToken(user, testSecret, time.Hour)
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestProfileHandlers_RequireAuthentication(t *testing.T) {
	for _, c := range [][2]string{{"PUT", "/api/v1/me/profile"}, {"GET", "/api/v1/me/avatar"}, {"PUT", "/api/v1/me/avatar"}, {"DELETE", "/api/v1/me/avatar"}} {
		if rec := serveMux(&fakeService{}, c[0], c[1], `{"display_name":"x"}`, nil, uuid.Nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s sin token: %d", c[0], c[1], rec.Code)
		}
	}
}

func TestPutProfileHandler_BodiesAndUserFromToken(t *testing.T) {
	user := uuid.New()
	svc := &fakeService{identity: Identity{Username: "mateo", DisplayName: "Mateo S."}}

	rec := serveMux(svc, "PUT", "/api/v1/me/profile", `{"display_name":"Mateo S."}`, nil, user)
	var body identityResponse
	json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusOK || svc.calledBy != user || svc.gotName == nil || *svc.gotName != "Mateo S." ||
		body.Username != "mateo" || body.DisplayName != "Mateo S." {
		t.Fatalf("%d %+v %+v", rec.Code, svc, body)
	}

	// null quita el nombre.
	svc.gotName = new(string)
	if rec := serveMux(svc, "PUT", "/api/v1/me/profile", `{"display_name":null}`, nil, user); rec.Code != http.StatusOK || svc.gotName != nil {
		t.Fatalf("null: %d %v", rec.Code, svc.gotName)
	}

	for _, bad := range []string{``, `{}`, `no json`, `{"display_name":5}`, `{"display_name":"a","username":"otro"}`, `{"display_name":["a"]}`} {
		if rec := serveMux(&fakeService{}, "PUT", "/api/v1/me/profile", bad, nil, user); rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: esperado 400, fue %d", bad, rec.Code)
		}
	}
	// Reglas del servicio -> 400.
	svc = &fakeService{identityErr: ErrInvalidDisplayName}
	if rec := serveMux(svc, "PUT", "/api/v1/me/profile", `{"display_name":"x"}`, nil, user); rec.Code != http.StatusBadRequest {
		t.Fatalf("nombre inválido: %d", rec.Code)
	}
}

func TestPutAvatarHandler_StatusCodes(t *testing.T) {
	user := uuid.New()
	cases := []struct {
		name string
		err  error
		body string
		want int
	}{
		{"ok", nil, "bytes", http.StatusOK},
		{"inválida", ErrInvalidAvatar, "bytes", http.StatusUnsupportedMediaType},
		{"grande según el servicio", ErrAvatarTooLarge, "bytes", http.StatusRequestEntityTooLarge},
		{"grande según el límite del body", nil, strings.Repeat("x", MaxAvatarBytes+1), http.StatusRequestEntityTooLarge},
		{"error interno", errors.New("secreto interno"), "bytes", http.StatusInternalServerError},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := &fakeService{identityErr: c.err, identity: Identity{HasAvatar: true}}
			rec := serveMux(svc, "PUT", "/api/v1/me/avatar", c.body, map[string]string{
				"Content-Type": "image/png", "Content-Disposition": `attachment; filename="../../etc/passwd"`,
			}, user)
			if rec.Code != c.want || strings.Contains(rec.Body.String(), "secreto") {
				t.Fatalf("esperado %d, fue %d %s", c.want, rec.Code, rec.Body.String())
			}
			if c.want == http.StatusOK && (svc.calledBy != user || string(svc.gotBytes) != "bytes") {
				t.Fatalf("debe pasar los bytes del body y el usuario del token: %+v", svc)
			}
		})
	}
}

func TestGetAvatarHandler_HeadersEtagAndNotFound(t *testing.T) {
	user := uuid.New()
	updated := time.Unix(1_700_000_000, 5)
	svc := &fakeService{avatar: Avatar{Data: []byte("img"), ContentType: "image/png", UpdatedAt: updated}}

	rec := serveMux(svc, "GET", "/api/v1/me/avatar", "", nil, user)
	if rec.Code != http.StatusOK || rec.Body.String() != "img" || rec.Header().Get("Content-Type") != "image/png" ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(rec.Header().Get("Cache-Control"), "private") ||
		svc.calledBy != user {
		t.Fatalf("respuesta inesperada: %d %v", rec.Code, rec.Header())
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("falta ETag")
	}
	if rec := serveMux(svc, "GET", "/api/v1/me/avatar", "", map[string]string{"If-None-Match": etag}, user); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("revalidación: %d", rec.Code)
	}

	svc.avatarErr = ErrNoAvatar
	if rec := serveMux(svc, "GET", "/api/v1/me/avatar", "", nil, user); rec.Code != http.StatusNotFound {
		t.Fatalf("sin foto: %d", rec.Code)
	}
}

func TestDeleteAvatarHandler_Returns204(t *testing.T) {
	svc := &fakeService{}
	user := uuid.New()
	if rec := serveMux(svc, "DELETE", "/api/v1/me/avatar", "", nil, user); rec.Code != http.StatusNoContent || svc.removed != 1 || svc.calledBy != user {
		t.Fatalf("%d %+v", rec.Code, svc)
	}
}

func TestMeHandler_IncludesDisplayNameAndAvatarFlag(t *testing.T) {
	user := uuid.New()
	svc := &fakeService{me: Me{ID: user, Username: "mateo", DisplayName: "Mateo S.", HasAvatar: true}}
	rec := serve(t, MeHandler(svc), http.MethodGet, "", user, true)
	var body meResponse
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Username != "mateo" || body.DisplayName != "Mateo S." || !body.HasAvatar {
		t.Fatalf("body inesperado: %+v", body)
	}
}
