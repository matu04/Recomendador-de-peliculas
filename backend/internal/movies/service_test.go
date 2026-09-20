package movies

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeProvider struct {
	genresCalls    int
	genresLanguage string
	genresResult   []Genre
	genresErr      error
	detailCalls    int
	detailID       int
	detailLanguage string
	detailResult   MovieDetail
	detailErr      error
	posterCalls    int
	posterResult   string
	posterErr      error

	popularCalledWith int
	listLanguage      string
	searchCalledWith  struct {
		query string
		page  int
	}
	result PagedResult
	err    error
}

func (f *fakeProvider) Genres(ctx context.Context, tmdbLanguage string) ([]Genre, error) {
	f.genresCalls++
	f.genresLanguage = tmdbLanguage
	return f.genresResult, f.genresErr
}

func (f *fakeProvider) Detail(ctx context.Context, id int, tmdbLanguage string) (MovieDetail, error) {
	f.detailCalls++
	f.detailID, f.detailLanguage = id, tmdbLanguage
	return f.detailResult, f.detailErr
}

func (f *fakeProvider) Poster(ctx context.Context, id int) (string, error) {
	f.posterCalls++
	return f.posterResult, f.posterErr
}

func (f *fakeProvider) Popular(ctx context.Context, page int, tmdbLanguage string) (PagedResult, error) {
	f.popularCalledWith = page
	f.listLanguage = tmdbLanguage
	return f.result, f.err
}

func (f *fakeProvider) Search(ctx context.Context, query string, page int, tmdbLanguage string) (PagedResult, error) {
	f.listLanguage = tmdbLanguage
	f.searchCalledWith.query = query
	f.searchCalledWith.page = page
	return f.result, f.err
}

func TestService_Popular_DefaultAndValidPage(t *testing.T) {
	provider := &fakeProvider{result: PagedResult{Page: 3}}
	svc := NewService(provider)

	result, err := svc.Popular(context.Background(), 3, "")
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

		_, err := svc.Popular(context.Background(), page, "")
		if !errors.Is(err, ErrInvalidPage) {
			t.Fatalf("page=%d: se esperaba ErrInvalidPage, fue %v", page, err)
		}
	}
}

func TestService_Popular_BoundaryPagesAreValid(t *testing.T) {
	for _, page := range []int{1, 500} {
		provider := &fakeProvider{}
		svc := NewService(provider)

		if _, err := svc.Popular(context.Background(), page, ""); err != nil {
			t.Fatalf("page=%d no debería ser inválida: %v", page, err)
		}
	}
}

func TestService_Search_EmptyQuery(t *testing.T) {
	provider := &fakeProvider{}
	svc := NewService(provider)

	_, err := svc.Search(context.Background(), "", 1, "")
	if !errors.Is(err, ErrEmptyQuery) {
		t.Fatalf("se esperaba ErrEmptyQuery, fue %v", err)
	}
}

func TestService_Search_InvalidPage(t *testing.T) {
	provider := &fakeProvider{}
	svc := NewService(provider)

	_, err := svc.Search(context.Background(), "matrix", 501, "")
	if !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("se esperaba ErrInvalidPage, fue %v", err)
	}
}

func TestService_Search_PassesQueryAndPageToProvider(t *testing.T) {
	provider := &fakeProvider{result: PagedResult{Page: 2}}
	svc := NewService(provider)

	_, err := svc.Search(context.Background(), "matrix", 2, "")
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

	_, err := svc.Popular(context.Background(), 1, "")
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("se esperaba que el error del provider se propague, fue %v", err)
	}
}

func TestService_Genres_CachesPerLanguageAndMapsToTMDBTags(t *testing.T) {
	provider := &fakeProvider{genresResult: []Genre{{ID: 28, Name: "Acción"}}}
	svc := NewService(provider)

	for i := 0; i < 3; i++ {
		genres, err := svc.Genres(context.Background(), "es")
		if err != nil || len(genres) != 1 {
			t.Fatalf("llamada %d: %v, %v", i, genres, err)
		}
	}
	if provider.genresCalls != 1 || provider.genresLanguage != "es-ES" {
		t.Fatalf("se esperaba 1 sola llamada a TMDB con es-ES, hubo %d con %q", provider.genresCalls, provider.genresLanguage)
	}

	if _, err := svc.Genres(context.Background(), "en"); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if provider.genresCalls != 2 || provider.genresLanguage != "en-US" {
		t.Fatalf("otro idioma debe consultar de nuevo con en-US, hubo %d con %q", provider.genresCalls, provider.genresLanguage)
	}
}

func TestService_Genres_EmptyLanguageDefaultsToSpanish(t *testing.T) {
	provider := &fakeProvider{genresResult: []Genre{{ID: 28, Name: "Acción"}}}

	if _, err := NewService(provider).Genres(context.Background(), ""); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if provider.genresLanguage != "es-ES" {
		t.Fatalf("se esperaba es-ES, fue %q", provider.genresLanguage)
	}
}

func TestService_Genres_InvalidLanguage_DoesNotCallProvider(t *testing.T) {
	provider := &fakeProvider{}

	_, err := NewService(provider).Genres(context.Background(), "fr")

	if !errors.Is(err, ErrInvalidLanguage) || provider.genresCalls != 0 {
		t.Fatalf("se esperaba ErrInvalidLanguage sin llamar al provider, fue %v (llamadas=%d)", err, provider.genresCalls)
	}
}

func TestService_Genres_RefreshesAfterTTL(t *testing.T) {
	provider := &fakeProvider{genresResult: []Genre{{ID: 1, Name: "A"}}}
	svc := NewService(provider)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	svc.Genres(context.Background(), "es")
	now = now.Add(genresCacheTTL - time.Minute)
	svc.Genres(context.Background(), "es")
	if provider.genresCalls != 1 {
		t.Fatalf("dentro del TTL no debe volver a consultar, hubo %d llamadas", provider.genresCalls)
	}

	now = now.Add(2 * time.Minute)
	svc.Genres(context.Background(), "es")
	if provider.genresCalls != 2 {
		t.Fatalf("vencido el TTL debe consultar de nuevo, hubo %d llamadas", provider.genresCalls)
	}
}

func TestService_Genres_ServesStaleCopyWhenRefreshFails(t *testing.T) {
	provider := &fakeProvider{genresResult: []Genre{{ID: 1, Name: "A"}}}
	svc := NewService(provider)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	svc.Genres(context.Background(), "es")

	now = now.Add(genresCacheTTL + time.Hour)
	provider.genresErr = ErrUpstream
	genres, err := svc.Genres(context.Background(), "es")

	if err != nil || len(genres) != 1 {
		t.Fatalf("se esperaba la copia vencida sin error, fue %v, %v", genres, err)
	}
}

func TestService_Genres_UpstreamErrorWithoutCache_IsReturned(t *testing.T) {
	provider := &fakeProvider{genresErr: ErrUpstream}

	_, err := NewService(provider).Genres(context.Background(), "es")

	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("se esperaba ErrUpstream, fue %v", err)
	}
}

func TestService_Detail_MapsLanguageAndPassesID(t *testing.T) {
	provider := &fakeProvider{detailResult: MovieDetail{ID: 603}}

	detail, err := NewService(provider).Detail(context.Background(), 603, "en")

	if err != nil || detail.ID != 603 || provider.detailID != 603 || provider.detailLanguage != "en-US" {
		t.Fatalf("resultado inesperado: %+v, %v (id=%d, idioma=%q)", detail, err, provider.detailID, provider.detailLanguage)
	}
	NewService(provider).Detail(context.Background(), 1, "")
	if provider.detailLanguage != "es-ES" {
		t.Fatalf("sin idioma se usa español, fue %q", provider.detailLanguage)
	}
}

func TestService_Detail_InvalidInput_DoesNotCallTheProvider(t *testing.T) {
	provider := &fakeProvider{}
	svc := NewService(provider)

	for _, id := range []int{0, -5} {
		if _, err := svc.Detail(context.Background(), id, "es"); !errors.Is(err, ErrInvalidMovieID) {
			t.Errorf("id %d: se esperaba ErrInvalidMovieID, fue %v", id, err)
		}
	}
	if _, err := svc.Detail(context.Background(), 1, "fr"); !errors.Is(err, ErrInvalidLanguage) {
		t.Errorf("idioma inválido: %v", err)
	}
	if provider.detailCalls != 0 {
		t.Fatalf("no debe llamar a TMDB con entradas inválidas (%d llamadas)", provider.detailCalls)
	}
}

func TestService_PopularAndSearch_UseTMDBLanguage(t *testing.T) {
	provider := &fakeProvider{}
	svc := NewService(provider)

	for language, want := range map[string]string{"": "es-ES", "es": "es-ES", "en": "en-US"} {
		if _, err := svc.Popular(context.Background(), 1, language); err != nil {
			t.Fatalf("popular %q: %v", language, err)
		}
		if provider.listLanguage != want {
			t.Fatalf("popular %q: idioma de TMDB esperado %s, fue %s", language, want, provider.listLanguage)
		}
		if _, err := svc.Search(context.Background(), "matrix", 1, language); err != nil {
			t.Fatalf("search %q: %v", language, err)
		}
		if provider.listLanguage != want {
			t.Fatalf("search %q: idioma de TMDB esperado %s, fue %s", language, want, provider.listLanguage)
		}
	}
}

func TestService_PopularAndSearch_InvalidLanguage(t *testing.T) {
	svc := NewService(&fakeProvider{})
	if _, err := svc.Popular(context.Background(), 1, "fr"); !errors.Is(err, ErrInvalidLanguage) {
		t.Fatalf("popular: se esperaba ErrInvalidLanguage, fue %v", err)
	}
	if _, err := svc.Search(context.Background(), "matrix", 1, "fr"); !errors.Is(err, ErrInvalidLanguage) {
		t.Fatalf("search: se esperaba ErrInvalidLanguage, fue %v", err)
	}
}

func TestService_Poster_CachesByMovieAndDoesNotCacheErrors(t *testing.T) {
	provider := &fakeProvider{posterResult: "/en.jpg"}
	svc := NewService(provider)

	for i := 0; i < 3; i++ {
		if path, err := svc.Poster(context.Background(), 603); err != nil || path != "/en.jpg" {
			t.Fatalf("resultado inesperado: %q, %v", path, err)
		}
	}
	if provider.posterCalls != 1 {
		t.Fatalf("el póster debe consultarse una sola vez por película, fueron %d", provider.posterCalls)
	}

	failing := &fakeProvider{posterErr: ErrUpstream}
	svc = NewService(failing)
	svc.Poster(context.Background(), 1)
	svc.Poster(context.Background(), 1)
	if failing.posterCalls != 2 {
		t.Fatalf("un error no debe cachearse, llamadas: %d", failing.posterCalls)
	}
}

func TestService_Poster_InvalidID_DoesNotCallTheProvider(t *testing.T) {
	provider := &fakeProvider{}

	if _, err := NewService(provider).Poster(context.Background(), 0); !errors.Is(err, ErrInvalidMovieID) {
		t.Fatalf("se esperaba ErrInvalidMovieID, fue %v", err)
	}
	if provider.posterCalls != 0 {
		t.Fatalf("no debe llamar a TMDB con un id inválido")
	}
}
