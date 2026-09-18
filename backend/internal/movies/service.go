package movies

import (
	"context"
	"errors"
)

const (
	minPage = 1
	maxPage = 500
)

var (
	ErrInvalidPage = errors.New("page inválido")
	ErrEmptyQuery  = errors.New("query vacía")
)

// movieProvider es la interfaz mínima que Service necesita del proveedor
// de películas. Se define del lado consumidor para poder testear el
// Service con un fake, sin llamar a TMDB. *TMDBProvider la satisface
// sin cambios.
type movieProvider interface {
	Popular(ctx context.Context, page int) (PagedResult, error)
	Search(ctx context.Context, query string, page int) (PagedResult, error)
}

type Service struct {
	provider movieProvider
}

func NewService(provider movieProvider) *Service {
	return &Service{provider: provider}
}

func (s *Service) Popular(ctx context.Context, page int) (PagedResult, error) {
	if !validPage(page) {
		return PagedResult{}, ErrInvalidPage
	}
	return s.provider.Popular(ctx, page)
}

func (s *Service) Search(ctx context.Context, query string, page int) (PagedResult, error) {
	if query == "" {
		return PagedResult{}, ErrEmptyQuery
	}
	if !validPage(page) {
		return PagedResult{}, ErrInvalidPage
	}
	return s.provider.Search(ctx, query, page)
}

func validPage(page int) bool {
	return page >= minPage && page <= maxPage
}
