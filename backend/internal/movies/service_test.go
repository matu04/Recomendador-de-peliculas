package movies

import (
	"context"
	"errors"
	"testing"
)

type fakeProvider struct {
	popularCalledWith int
	searchCalledWith  struct {
		query string
		page  int
	}
	result PagedResult
	err    error
}

func (f *fakeProvider) Popular(ctx context.Context, page int) (PagedResult, error) {
	f.popularCalledWith = page
	return f.result, f.err
}

func (f *fakeProvider) Search(ctx context.Context, query string, page int) (PagedResult, error) {
	f.searchCalledWith.query = query
	f.searchCalledWith.page = page
	return f.result, f.err
}

func TestService_Popular_DefaultAndValidPage(t *testing.T) {
	provider := &fakeProvider{result: PagedResult{Page: 3}}
	svc := NewService(provider)

	result, err := svc.Popular(context.Background(), 3)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if provider.popularCalledWith != 3 {
		t.Fatalf("se esperaba que el provider reciba page=3, recibió %d", provider.popularCalledWith)
	}
	if result.Page != 3 {
		t.Fatalf("resultado inesperado: %+v", result)
	}
}

func TestService_Popular_InvalidPage(t *testing.T) {
	cases := []int{0, -1, 501}
	for _, page := range cases {
		provider := &fakeProvider{}
		svc := NewService(provider)

		_, err := svc.Popular(context.Background(), page)
		if !errors.Is(err, ErrInvalidPage) {
			t.Fatalf("page=%d: se esperaba ErrInvalidPage, fue %v", page, err)
		}
	}
}

func TestService_Popular_BoundaryPagesAreValid(t *testing.T) {
	for _, page := range []int{1, 500} {
		provider := &fakeProvider{}
		svc := NewService(provider)

		if _, err := svc.Popular(context.Background(), page); err != nil {
			t.Fatalf("page=%d no debería ser inválida: %v", page, err)
		}
	}
}

func TestService_Search_EmptyQuery(t *testing.T) {
	provider := &fakeProvider{}
	svc := NewService(provider)

	_, err := svc.Search(context.Background(), "", 1)
	if !errors.Is(err, ErrEmptyQuery) {
		t.Fatalf("se esperaba ErrEmptyQuery, fue %v", err)
	}
}

func TestService_Search_InvalidPage(t *testing.T) {
	provider := &fakeProvider{}
	svc := NewService(provider)

	_, err := svc.Search(context.Background(), "matrix", 501)
	if !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("se esperaba ErrInvalidPage, fue %v", err)
	}
}

func TestService_Search_PassesQueryAndPageToProvider(t *testing.T) {
	provider := &fakeProvider{result: PagedResult{Page: 2}}
	svc := NewService(provider)

	_, err := svc.Search(context.Background(), "matrix", 2)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if provider.searchCalledWith.query != "matrix" || provider.searchCalledWith.page != 2 {
		t.Fatalf("llamada al provider inesperada: %+v", provider.searchCalledWith)
	}
}

func TestService_PropagatesProviderError(t *testing.T) {
	provider := &fakeProvider{err: ErrUpstream}
	svc := NewService(provider)

	_, err := svc.Popular(context.Background(), 1)
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("se esperaba que el error del provider se propague, fue %v", err)
	}
}
