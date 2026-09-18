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
