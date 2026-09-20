//go:build integration

package profile

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"backend/internal/auth"
	"backend/internal/likes"
	"backend/internal/users"
)

// PostgreSQL REAL + un directorio temporal que hace de volumen de fotos. Se
// atraviesa HTTP → JWT → handlers → service → repositorio → disco.

// muxFor arma las rutas reales sobre el directorio dado (permite "reiniciar" la
// API construyendo otro mux sobre el mismo directorio).
func muxFor(t *testing.T, pool *pgxpool.Pool, dir string) *http.ServeMux {
	t.Helper()
	store, err := NewAvatarStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(users.NewRepository(pool), NewRepository(pool), likes.NewService(likes.NewRepository(pool)), 5).WithAvatars(store)
	requireAuth := auth.RequireAuth(testSecret)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/me", requireAuth(MeHandler(svc)))
	mux.Handle("PUT /api/v1/me/profile", requireAuth(PutProfileHandler(svc)))
	mux.Handle("GET /api/v1/me/avatar", requireAuth(GetAvatarHandler(svc)))
	mux.Handle("PUT /api/v1/me/avatar", requireAuth(PutAvatarHandler(svc)))
	mux.Handle("DELETE /api/v1/me/avatar", requireAuth(DeleteAvatarHandler(svc)))
	return mux
}

func callAs(mux *http.ServeMux, user uuid.UUID, method, path string, body []byte, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	token, _, _ := auth.GenerateToken(user, testSecret, time.Hour)
	req.Header.Set("Authorization", "Bearer "+token)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestIdentity_DisplayName_FallbackEditAndPersistence(t *testing.T) {
	pool := newTestPool(t)
	dir := t.TempDir()
	mux := muxFor(t, pool, dir)
	user := createUser(t, pool)
	repo := users.NewRepository(pool)
	before, _ := repo.FindByID(context.Background(), user)

	// Sin nombre visible: se usa el username (usuarios previos a la migración).
	if rec := callAs(mux, user, "GET", "/api/v1/me", nil); !strings.Contains(rec.Body.String(), `"display_name":"`+before.Username+`"`) {
		t.Fatalf("fallback al username: %s", rec.Body.String())
	}

	if rec := callAs(mux, user, "PUT", "/api/v1/me/profile", []byte(`{"display_name":"  Mateo   Sepich "}`)); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"display_name":"Mateo Sepich"`) {
		t.Fatalf("edición: %d %s", rec.Code, rec.Body.String())
	}

	// "Cerrar sesión y volver a entrar" / reiniciar la API: otro mux, misma base.
	mux2 := muxFor(t, pool, dir)
	rec := callAs(mux2, user, "GET", "/api/v1/me", nil)
	if !strings.Contains(rec.Body.String(), `"display_name":"Mateo Sepich"`) || !strings.Contains(rec.Body.String(), `"username":"`+before.Username+`"`) {
		t.Fatalf("persistencia: %s", rec.Body.String())
	}

	// El username de autenticación no cambió: el login sigue encontrando al usuario.
	after, err := repo.FindByUsername(context.Background(), before.Username)
	if err != nil || after.ID != user || after.PasswordHash != before.PasswordHash {
		t.Fatalf("el username y las credenciales no deben cambiar: %v", err)
	}

	// Quitar el nombre vuelve al username.
	callAs(mux2, user, "PUT", "/api/v1/me/profile", []byte(`{"display_name":null}`))
	if rec := callAs(mux2, user, "GET", "/api/v1/me", nil); !strings.Contains(rec.Body.String(), `"display_name":"`+before.Username+`"`) {
		t.Fatalf("tras quitarlo: %s", rec.Body.String())
	}

	for _, bad := range []string{`{"display_name":"` + strings.Repeat("x", 41) + `"}`, `{"display_name":"a\nb"}`, `{"display_name":"a​b"}`} {
		if rec := callAs(mux2, user, "PUT", "/api/v1/me/profile", []byte(bad)); rec.Code != http.StatusBadRequest {
			t.Errorf("%q: esperado 400, fue %d", bad, rec.Code)
		}
	}
}

func TestIdentity_DisplayName_IsIndependentPerUser(t *testing.T) {
	pool := newTestPool(t)
	mux := muxFor(t, pool, t.TempDir())
	a, b := createUser(t, pool), createUser(t, pool)

	callAs(mux, a, "PUT", "/api/v1/me/profile", []byte(`{"display_name":"Ana"}`))
	callAs(mux, b, "PUT", "/api/v1/me/profile", []byte(`{"display_name":"Beto","username":"ana"}`)) // campo ajeno: 400
	if rec := callAs(mux, a, "GET", "/api/v1/me", nil); !strings.Contains(rec.Body.String(), `"display_name":"Ana"`) {
		t.Fatalf("el nombre de A no debe cambiar: %s", rec.Body.String())
	}
}

func TestIdentity_Avatar_UploadReplaceDeleteAndNoLeftovers(t *testing.T) {
	pool := newTestPool(t)
	dir := t.TempDir()
	mux := muxFor(t, pool, dir)
	user := createUser(t, pool)
	png := pngBytes(t, 6, 6)
	jpg := jpegBytes(t)

	if rec := callAs(mux, user, "GET", "/api/v1/me/avatar", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("sin foto: %d", rec.Code)
	}

	// Subida. El nombre y el Content-Type que declara el cliente no influyen.
	rec := callAs(mux, user, "PUT", "/api/v1/me/avatar", png,
		"Content-Type", "text/html", "Content-Disposition", `attachment; filename="../../etc/passwd.html"`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"has_avatar":true`) {
		t.Fatalf("subida: %d %s", rec.Code, rec.Body.String())
	}
	got := callAs(mux, user, "GET", "/api/v1/me/avatar", nil)
	if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), png) || got.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("lectura: %d %s", got.Code, got.Header().Get("Content-Type"))
	}
	if files := allFiles(t, dir); len(files) != 1 || filepath.Dir(files[0]) != user.String() || filepath.Ext(files[0]) != ".png" {
		t.Fatalf("el archivo debe estar en <uuid>/<versión>.png: %v", files)
	}
	if rec := callAs(mux, user, "GET", "/api/v1/me", nil); !strings.Contains(rec.Body.String(), `"has_avatar":true`) {
		t.Fatalf("/me debe indicar que hay foto: %s", rec.Body.String())
	}

	// Revalidación con ETag.
	etag := got.Header().Get("ETag")
	if rec := callAs(mux, user, "GET", "/api/v1/me/avatar", nil, "If-None-Match", etag); rec.Code != http.StatusNotModified {
		t.Fatalf("ETag: %d", rec.Code)
	}

	// Reemplazo por otro formato: cambia el ETag y no queda el archivo viejo.
	time.Sleep(5 * time.Millisecond)
	if rec := callAs(mux, user, "PUT", "/api/v1/me/avatar", jpg); rec.Code != http.StatusOK {
		t.Fatalf("reemplazo: %d", rec.Code)
	}
	got2 := callAs(mux, user, "GET", "/api/v1/me/avatar", nil)
	if !bytes.Equal(got2.Body.Bytes(), jpg) || got2.Header().Get("Content-Type") != "image/jpeg" || got2.Header().Get("ETag") == etag {
		t.Fatalf("la foto nueva debe servirse con ETag distinto")
	}
	if files := allFiles(t, dir); len(files) != 1 || filepath.Dir(files[0]) != user.String() || filepath.Ext(files[0]) != ".jpg" {
		t.Fatalf("debe quedar un solo archivo (el jpg): %v", files)
	}

	// Eliminación: vuelve al avatar predeterminado, sin archivos ni metadatos.
	if rec := callAs(mux, user, "DELETE", "/api/v1/me/avatar", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("baja: %d", rec.Code)
	}
	if rec := callAs(mux, user, "DELETE", "/api/v1/me/avatar", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("la baja es idempotente: %d", rec.Code)
	}
	if rec := callAs(mux, user, "GET", "/api/v1/me/avatar", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("tras la baja: %d", rec.Code)
	}
	if files := allFiles(t, dir); len(files) != 0 {
		t.Fatalf("no debe quedar ningún archivo: %v", files)
	}
	var contentType *string
	pool.QueryRow(context.Background(), `SELECT avatar_content_type FROM users WHERE id = $1`, user).Scan(&contentType)
	if contentType != nil {
		t.Fatalf("los metadatos deben limpiarse: %v", *contentType)
	}
}

func TestIdentity_Avatar_InvalidAndOversizedFilesAreRejectedWithoutSideEffects(t *testing.T) {
	pool := newTestPool(t)
	dir := t.TempDir()
	mux := muxFor(t, pool, dir)
	user := createUser(t, pool)
	original := pngBytes(t, 4, 4)
	callAs(mux, user, "PUT", "/api/v1/me/avatar", original)

	cases := []struct {
		name string
		body []byte
		want int
	}{
		{"texto renombrado como imagen", []byte("hola"), http.StatusUnsupportedMediaType},
		{"HTML", []byte("<html>"), http.StatusUnsupportedMediaType},
		{"WebP (solo se admiten JPEG y PNG)", webpBytes(), http.StatusUnsupportedMediaType},
		{"vacío", nil, http.StatusUnsupportedMediaType},
		{"PNG truncado", []byte("\x89PNG\r\n\x1a\n"), http.StatusUnsupportedMediaType},
		{"más de 2 MiB", append(pngBytes(t, 4, 4), make([]byte, MaxAvatarBytes)...), http.StatusRequestEntityTooLarge},
	}
	for _, c := range cases {
		if rec := callAs(mux, user, "PUT", "/api/v1/me/avatar", c.body, "Content-Type", "image/png"); rec.Code != c.want {
			t.Errorf("%s: esperado %d, fue %d", c.name, c.want, rec.Code)
		}
	}
	// La foto original sigue intacta.
	got := callAs(mux, user, "GET", "/api/v1/me/avatar", nil)
	if !bytes.Equal(got.Body.Bytes(), original) || len(allFiles(t, dir)) != 1 {
		t.Fatalf("un rechazo no debe alterar la foto vigente ni dejar archivos")
	}
}

func TestIdentity_Avatar_UsersAreIsolated(t *testing.T) {
	pool := newTestPool(t)
	dir := t.TempDir()
	mux := muxFor(t, pool, dir)
	a, b := createUser(t, pool), createUser(t, pool)
	imgA, imgB := pngBytes(t, 4, 4), jpegBytes(t)
	callAs(mux, a, "PUT", "/api/v1/me/avatar", imgA)

	// B no tiene foto: no ve la de A (no existe ninguna ruta con el id de otro).
	if rec := callAs(mux, b, "GET", "/api/v1/me/avatar", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("B no debe ver la foto de A: %d", rec.Code)
	}
	// Las operaciones de B solo afectan a B.
	callAs(mux, b, "PUT", "/api/v1/me/avatar", imgB)
	callAs(mux, b, "DELETE", "/api/v1/me/avatar", nil)
	callAs(mux, b, "PUT", "/api/v1/me/avatar", imgB)

	gotA := callAs(mux, a, "GET", "/api/v1/me/avatar", nil)
	gotB := callAs(mux, b, "GET", "/api/v1/me/avatar", nil)
	if !bytes.Equal(gotA.Body.Bytes(), imgA) || !bytes.Equal(gotB.Body.Bytes(), imgB) {
		t.Fatalf("cada usuario ve su propia foto")
	}
	// No hay forma de pasar otro id: el id del path o del body se ignora.
	if rec := callAs(mux, b, "PUT", "/api/v1/me/avatar?user_id="+a.String(), imgB, "X-User-Id", a.String()); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	if got := callAs(mux, a, "GET", "/api/v1/me/avatar", nil); !bytes.Equal(got.Body.Bytes(), imgA) {
		t.Fatalf("la foto de A no debe cambiar")
	}
	files := allFiles(t, dir)
	if len(files) != 2 {
		t.Fatalf("un archivo por usuario: %v", files)
	}
	for _, f := range files {
		if d := filepath.Dir(f); d != a.String() && d != b.String() {
			t.Fatalf("archivo fuera del subdirectorio de un usuario: %s", f)
		}
	}
}

func TestIdentity_Avatar_SurvivesARestart(t *testing.T) {
	pool := newTestPool(t)
	dir := t.TempDir()
	user := createUser(t, pool)
	img := pngBytes(t, 5, 5)
	callAs(muxFor(t, pool, dir), user, "PUT", "/api/v1/me/avatar", img)

	// "Reinicio": todo el estado en memoria se pierde; solo quedan la base y el volumen.
	got := callAs(muxFor(t, pool, dir), user, "GET", "/api/v1/me/avatar", nil)
	if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), img) {
		t.Fatalf("la foto debe persistir: %d", got.Code)
	}
}

func TestIdentity_DatabaseConstraintsAndMigrationDefaults(t *testing.T) {
	pool := newTestPool(t)
	user := createUser(t, pool)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `UPDATE users SET display_name = $2 WHERE id = $1`, user, strings.Repeat("x", 41)); err == nil {
		t.Error("el CHECK debe rechazar un nombre de más de 40 caracteres")
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET display_name = '' WHERE id = $1`, user); err == nil {
		t.Error("el CHECK debe rechazar un nombre vacío (se usa NULL)")
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET avatar_content_type = 'image/gif', avatar_updated_at = now() WHERE id = $1`, user); err == nil {
		t.Error("el CHECK debe rechazar tipos no admitidos")
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET avatar_content_type = 'image/png' WHERE id = $1`, user); err == nil {
		t.Error("el CHECK exige tipo y fecha juntos")
	}
	// Los usuarios nuevos (y los previos a la migración) quedan sin nombre ni foto.
	u, _ := users.NewRepository(pool).FindByID(ctx, user)
	if u.DisplayName != nil || u.HasAvatar() || u.VisibleName() != u.Username {
		t.Fatalf("valores por defecto inesperados: %+v", u)
	}
}

func TestIdentity_AnUnusableAvatarDirectoryIsDetectedAtStartup(t *testing.T) {
	// Un directorio imposible (dentro de un archivo regular) se detecta al arrancar,
	// no en la primera subida de una foto.
	file := filepath.Join(t.TempDir(), "es-un-archivo")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAvatarStore(filepath.Join(file, "avatars")); err == nil {
		t.Fatal("una ruta imposible debe rechazarse al inicio")
	}
}

// failingUsers es el users.Repository real (PostgreSQL) con fallos inyectados.
type failingUsers struct {
	*users.Repository
	failSet, failClear bool
}

func (f *failingUsers) SetAvatar(ctx context.Context, id uuid.UUID, ct string, at time.Time) (users.User, error) {
	if f.failSet {
		return users.User{}, errors.New("postgres caído (simulado)")
	}
	return f.Repository.SetAvatar(ctx, id, ct, at)
}

func (f *failingUsers) ClearAvatar(ctx context.Context, id uuid.UUID) (users.User, error) {
	if f.failClear {
		return users.User{}, errors.New("postgres caído (simulado)")
	}
	return f.Repository.ClearAvatar(ctx, id)
}

func realService(t *testing.T, pool *pgxpool.Pool, dir string, repo userStore) *Service {
	t.Helper()
	store, err := NewAvatarStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return NewService(repo, NewRepository(pool), likes.NewService(likes.NewRepository(pool)), 5).WithAvatars(store)
}

func TestIdentity_SameFormatReplace_PostgresFailureKeepsThePreviousPhoto(t *testing.T) {
	pool := newTestPool(t)
	dir := t.TempDir()
	failing := &failingUsers{Repository: users.NewRepository(pool)}
	svc := realService(t, pool, dir, failing)
	user := createUser(t, pool)
	ctx := context.Background()
	original := pngBytes(t, 6, 6)
	if _, err := svc.SetAvatar(ctx, user, original); err != nil {
		t.Fatal(err)
	}
	before := allFiles(t, dir)
	var rowBefore *time.Time
	pool.QueryRow(ctx, `SELECT avatar_updated_at FROM users WHERE id = $1`, user).Scan(&rowBefore)

	failing.failSet = true
	if _, err := svc.SetAvatar(ctx, user, pngBytes(t, 9, 9)); err == nil { // mismo formato
		t.Fatal("debe propagar el error de la base")
	}
	failing.failSet = false

	avatar, err := svc.GetAvatar(ctx, user)
	if err != nil || !bytes.Equal(avatar.Data, original) {
		t.Fatalf("la foto anterior debe seguir disponible y sin cambios: %v", err)
	}
	if got := allFiles(t, dir); !slices.Equal(got, before) {
		t.Fatalf("no deben quedar archivos nuevos ni temporales: antes %v, después %v", before, got)
	}
	var rowAfter *time.Time
	pool.QueryRow(ctx, `SELECT avatar_updated_at FROM users WHERE id = $1`, user).Scan(&rowAfter)
	if rowBefore == nil || rowAfter == nil || !rowBefore.Equal(*rowAfter) {
		t.Fatalf("la fila no debe haber cambiado")
	}

	failing.failClear = true
	if _, err := svc.RemoveAvatar(ctx, user); err == nil {
		t.Fatal("la baja debe propagar el error")
	}
	if avatar, err := svc.GetAvatar(ctx, user); err != nil || !bytes.Equal(avatar.Data, original) {
		t.Fatalf("si la baja falla la foto sigue disponible: %v", err)
	}
}

func TestIdentity_TheVersionSurvivesThePostgresRoundTrip(t *testing.T) {
	// El nombre del archivo lleva la versión (microsegundos): PostgreSQL debe
	// devolver exactamente el mismo instante que se guardó.
	pool := newTestPool(t)
	dir := t.TempDir()
	svc := realService(t, pool, dir, users.NewRepository(pool))
	user := createUser(t, pool)
	ctx := context.Background()
	img := pngBytes(t, 5, 5)
	if _, err := svc.SetAvatar(ctx, user, img); err != nil {
		t.Fatal(err)
	}
	files := allFiles(t, dir)
	var updated time.Time
	pool.QueryRow(ctx, `SELECT avatar_updated_at FROM users WHERE id = $1`, user).Scan(&updated)
	if want := filepath.Join(user.String(), strconv.FormatInt(updated.UnixMicro(), 10)+".png"); len(files) != 1 || files[0] != want {
		t.Fatalf("el archivo debe corresponder a avatar_updated_at:\n got %v\nwant %s", files, want)
	}
}

func TestIdentity_ConcurrentReplacesAndRemovesWithRealPostgres_StayConsistent(t *testing.T) {
	pool := newTestPool(t)
	dir := t.TempDir()
	svc := realService(t, pool, dir, users.NewRepository(pool))
	a, b := createUser(t, pool), createUser(t, pool)
	ctx := context.Background()

	imagesFor := func(base int) [][]byte {
		var out [][]byte
		for i := range 5 {
			out = append(out, pngBytes(t, base+i, base+i)) // mismo formato: el caso original
		}
		return append(out, jpegBytes(t))
	}
	uploaded := map[uuid.UUID][][]byte{a: imagesFor(4), b: imagesFor(30)}

	var wg sync.WaitGroup
	for round := range 6 {
		for _, user := range []uuid.UUID{a, b} {
			for i, img := range uploaded[user] {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, err := svc.SetAvatar(ctx, user, img); err != nil {
						t.Errorf("reemplazo: %v", err)
					}
				}()
				if (round+i)%4 == 0 {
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
	}
	wg.Wait()

	// Invariante: lo que la base referencia existe, es una de las imágenes SUBIDAS POR
	// ESE usuario (nunca la de otro) y no hay archivos de más.
	perUser := map[string]int{}
	for _, f := range allFiles(t, dir) {
		perUser[filepath.Dir(f)]++
	}
	for _, user := range []uuid.UUID{a, b} {
		var hasPhoto bool
		pool.QueryRow(ctx, `SELECT avatar_content_type IS NOT NULL FROM users WHERE id = $1`, user).Scan(&hasPhoto)
		if !hasPhoto {
			if perUser[user.String()] != 0 {
				t.Fatalf("sin foto en la base no debe haber archivos de %s", user)
			}
			continue
		}
		if perUser[user.String()] != 1 {
			t.Fatalf("con foto debe haber exactamente un archivo (hay %d)", perUser[user.String()])
		}
		avatar, err := svc.GetAvatar(ctx, user)
		if err != nil {
			t.Fatalf("la foto referenciada debe existir: %v", err)
		}
		found := false
		for _, img := range uploaded[user] {
			found = found || bytes.Equal(avatar.Data, img)
		}
		if !found {
			t.Fatal("se sirvió una imagen que este usuario no subió")
		}
	}
	for dirName := range perUser {
		if dirName != a.String() && dirName != b.String() {
			t.Fatalf("directorio inesperado: %s", dirName)
		}
	}
}

func TestIdentity_ALegacyPhotoKeepsWorkingAndIsMigratedOnTheFirstChange(t *testing.T) {
	// Fotos guardadas por la versión anterior: <uuid>.<ext> junto al directorio base.
	pool := newTestPool(t)
	dir := t.TempDir()
	svc := realService(t, pool, dir, users.NewRepository(pool))
	user := createUser(t, pool)
	ctx := context.Background()
	legacy := pngBytes(t, 3, 3)
	os.WriteFile(filepath.Join(dir, user.String()+".png"), legacy, 0o600)
	pool.Exec(ctx, `UPDATE users SET avatar_content_type = 'image/png', avatar_updated_at = now() WHERE id = $1`, user)

	if avatar, err := svc.GetAvatar(ctx, user); err != nil || !bytes.Equal(avatar.Data, legacy) {
		t.Fatalf("la foto con el nombre antiguo debe seguir sirviéndose: %v", err)
	}
	next := pngBytes(t, 8, 8)
	if _, err := svc.SetAvatar(ctx, user, next); err != nil {
		t.Fatal(err)
	}
	if avatar, _ := svc.GetAvatar(ctx, user); !bytes.Equal(avatar.Data, next) {
		t.Fatal("se sirve la nueva")
	}
	if files := allFiles(t, dir); len(files) != 1 || filepath.Dir(files[0]) != user.String() {
		t.Fatalf("el archivo antiguo debe eliminarse y quedar el nuevo formato: %v", files)
	}
}
