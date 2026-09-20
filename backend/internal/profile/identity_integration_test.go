//go:build integration

package profile

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	if files := names(mustReadDir(t, dir)); len(files) != 1 || files[0] != user.String()+".png" {
		t.Fatalf("el archivo debe llamarse <uuid>.png: %v", files)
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
	if files := names(mustReadDir(t, dir)); len(files) != 1 || files[0] != user.String()+".jpg" {
		t.Fatalf("debe quedar un solo archivo: %v", files)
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
	if len(mustReadDir(t, dir)) != 0 {
		t.Fatalf("no debe quedar ningún archivo: %v", names(mustReadDir(t, dir)))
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
	if !bytes.Equal(got.Body.Bytes(), original) || len(mustReadDir(t, dir)) != 1 {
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
	files := names(mustReadDir(t, dir))
	if len(files) != 2 {
		t.Fatalf("un archivo por usuario: %v", files)
	}
	for _, f := range files {
		if f != a.String()+".png" && f != b.String()+".jpg" {
			t.Fatalf("archivo inesperado: %s", f)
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
