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
	"strings"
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

func TestAvatarStore_SaveReadReplaceAndPrune(t *testing.T) {
	dir := t.TempDir()
	store, err := NewAvatarStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.New()

	if err := store.Save(user, "png", []byte("uno")); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Read(user, "png"); err != nil || string(got) != "uno" {
		t.Fatalf("lectura: %q %v", got, err)
	}
	// Reemplazo en el mismo formato: un solo archivo con el contenido nuevo.
	store.Save(user, "png", []byte("dos"))
	if got, _ := store.Read(user, "png"); string(got) != "dos" {
		t.Fatalf("reemplazo: %q", got)
	}
	// Reemplazo en otro formato + Prune: queda solo el vigente.
	store.Save(user, "jpg", []byte("tres"))
	store.Prune(user, "jpg")
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != user.String()+".jpg" {
		t.Fatalf("debe quedar solo <uuid>.jpg, hay %v", names(entries))
	}
	if _, err := store.Read(user, "png"); !errors.Is(err, ErrNoAvatar) {
		t.Fatalf("el png viejo no debe existir: %v", err)
	}
	// Prune total (baja) e idempotencia.
	store.Prune(user, "")
	store.Prune(user, "")
	store.Delete(user, "png")
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("no debe quedar ningún archivo: %v", names(entries))
	}
}

func names(entries []os.DirEntry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestAvatarStore_FilesAreNamedByUUIDAndPrivate(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewAvatarStore(dir)
	user := uuid.New()
	store.Save(user, "png", []byte("x"))

	info, err := os.Stat(filepath.Join(dir, user.String()+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("permisos del archivo: %v", info.Mode().Perm())
	}
	// No quedan temporales.
	for _, e := range mustReadDir(t, dir) {
		if strings.HasPrefix(e.Name(), ".") {
			t.Fatalf("archivo temporal olvidado: %s", e.Name())
		}
	}
}

func mustReadDir(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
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
	if fake.user.Username != "mateo" {
		t.Fatalf("el username de autenticación no debe cambiar")
	}

	empty := ""
	identity, _ = svc.UpdateDisplayName(ctx, user, &empty)
	if identity.DisplayName != "mateo" || fake.user.DisplayName != nil {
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
	if got := names(mustReadDir(t, dir)); len(got) != 1 || got[0] != user.String()+".jpg" {
		t.Fatalf("debe quedar solo el jpg: %v", got)
	}

	identity, err = svc.RemoveAvatar(ctx, user)
	if err != nil || identity.HasAvatar {
		t.Fatalf("baja: %+v %v", identity, err)
	}
	if len(mustReadDir(t, dir)) != 0 {
		t.Fatal("la baja debe borrar el archivo")
	}
	if _, err := svc.RemoveAvatar(ctx, user); err != nil {
		t.Fatalf("la baja es idempotente: %v", err)
	}
}

func TestService_SetAvatar_InvalidFileChangesNothing(t *testing.T) {
	svc, fake, _, dir := avatarService(t, users.User{Username: "mateo"})
	if _, err := svc.SetAvatar(context.Background(), uuid.New(), []byte("texto")); !errors.Is(err, ErrInvalidAvatar) {
		t.Fatalf("esperado ErrInvalidAvatar: %v", err)
	}
	if fake.user.AvatarContentType != nil || len(mustReadDir(t, dir)) != 0 {
		t.Fatal("un archivo inválido no debe dejar rastro")
	}
}

func TestService_SetAvatar_DatabaseFailureRestoresThePreviousState(t *testing.T) {
	svc, fake, store, dir := avatarService(t, users.User{Username: "mateo"})
	ctx := context.Background()
	user := uuid.New()
	if _, err := svc.SetAvatar(ctx, user, pngBytes(t, 4, 4)); err != nil {
		t.Fatal(err)
	}

	fake.setAvatarErr = errors.New("postgres caído")
	if _, err := svc.SetAvatar(ctx, user, jpegBytes(t)); err == nil {
		t.Fatal("debe propagar el error de la base")
	}
	// La foto anterior sigue intacta y el JPEG nuevo no quedó huérfano.
	if got := names(mustReadDir(t, dir)); len(got) != 1 || got[0] != user.String()+".png" {
		t.Fatalf("debe seguir solo el png original: %v", got)
	}
	if data, err := store.Read(user, "png"); err != nil || !bytes.Equal(data, pngBytes(t, 4, 4)) {
		t.Fatalf("la foto anterior debe seguir sirviéndose: %v", err)
	}
	if fake.user.AvatarContentType == nil || *fake.user.AvatarContentType != "image/png" {
		t.Fatal("la base debe seguir apuntando al png")
	}
}

func TestService_GetAvatar_MissingFileIsTreatedAsNoAvatar(t *testing.T) {
	ct, now := "image/png", time.Now()
	svc, _, _, _ := avatarService(t, users.User{Username: "mateo", AvatarContentType: &ct, AvatarUpdatedAt: &now})
	if _, err := svc.GetAvatar(context.Background(), uuid.New()); !errors.Is(err, ErrNoAvatar) {
		t.Fatalf("la base apunta a un archivo inexistente: %v", err)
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
