package movies

// Movie es el DTO propio y acotado que exponemos al cliente.
// No refleja el objeto completo de TMDB: solo los campos que el
// producto necesita, para no acoplar la API a la forma de TMDB.
type Movie struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	PosterPath  string `json:"poster_path"`
	Overview    string `json:"overview"`
	ReleaseDate string `json:"release_date"`
}

// PagedResult es una página de resultados de TMDB ya mapeada a Movie.
type PagedResult struct {
	Page         int     `json:"page"`
	TotalPages   int     `json:"total_pages"`
	TotalResults int     `json:"total_results"`
	Results      []Movie `json:"results"`
}

// SearchCandidate es un resultado de búsqueda con los campos que
// recommendations necesita para identificar una película. No es un DTO
// del cliente (no tiene tags JSON). PosterPath es nil cuando TMDB no
// tiene poster; ReleaseDate llega tal cual la envía TMDB y puede estar
// vacía o ser inválida: el consumidor decide qué hacer con eso.
type SearchCandidate struct {
	ID            int
	Title         string
	OriginalTitle string
	ReleaseDate   string
	PosterPath    *string
}

// Genre es un género de películas de TMDB, con su nombre en el idioma pedido.
type Genre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
