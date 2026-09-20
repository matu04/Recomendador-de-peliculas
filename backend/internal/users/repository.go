package users

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound      = errors.New("usuario no encontrado")
	ErrUsernameTaken = errors.New("username ya registrado")
)

const uniqueViolationCode = "23505"

// userColumns son las columnas que lee scanUser, en el mismo orden.
const userColumns = `id, username, password_hash, created_at, display_name, avatar_content_type, avatar_updated_at`

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt,
		&u.DisplayName, &u.AvatarContentType, &u.AvatarUpdatedAt)
	return u, err
}

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) Create(ctx context.Context, username, passwordHash string) (User, error) {
	u, err := scanUser(r.pool.QueryRow(ctx,
		`INSERT INTO users (username, password_hash) VALUES ($1, $2)
		 RETURNING `+userColumns,
		username, passwordHash,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode {
			return User{}, ErrUsernameTaken
		}
		return User{}, err
	}
	return u, nil
}

func (r *Repository) FindByID(ctx context.Context, id uuid.UUID) (User, error) {
	u, err := scanUser(r.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1`,
		id,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	return u, nil
}

func (r *Repository) FindByUsername(ctx context.Context, username string) (User, error) {
	u, err := scanUser(r.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE username = $1`,
		username,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	return u, nil
}

// UpdateDisplayName guarda el nombre visible (nil lo quita: se vuelve a mostrar
// el username). El username y las credenciales nunca se tocan.
func (r *Repository) UpdateDisplayName(ctx context.Context, id uuid.UUID, displayName *string) (User, error) {
	return r.updateReturning(ctx, id, `SET display_name = $2`, displayName)
}

// SetAvatar registra los metadatos de una foto ya guardada en disco. updatedAt es
// la versión de la foto (parte del nombre del archivo): la elige quien guarda el
// archivo, antes de escribirlo, para que la foto anterior nunca se sobrescriba.
func (r *Repository) SetAvatar(ctx context.Context, id uuid.UUID, contentType string, updatedAt time.Time) (User, error) {
	return r.updateReturning(ctx, id, `SET avatar_content_type = $2, avatar_updated_at = $3`, contentType, updatedAt)
}

// ClearAvatar quita los metadatos de la foto. Idempotente.
func (r *Repository) ClearAvatar(ctx context.Context, id uuid.UUID) (User, error) {
	return r.updateReturning(ctx, id, `SET avatar_content_type = NULL, avatar_updated_at = NULL`)
}

// updateReturning ejecuta un UPDATE de la propia fila del usuario (el id sale
// siempre del token) y devuelve el resultado.
func (r *Repository) updateReturning(ctx context.Context, id uuid.UUID, set string, args ...any) (User, error) {
	u, err := scanUser(r.pool.QueryRow(ctx,
		`UPDATE users `+set+` WHERE id = $1 RETURNING `+userColumns,
		append([]any{id}, args...)...,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	return u, nil
}
