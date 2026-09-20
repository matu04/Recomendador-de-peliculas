// fakeproviders es un servidor de PRUEBAS que imita a Groq y a TMDB. Permite
// recorrer el flujo completo de recomendaciones (API → Redis → worker → Groq →
// TMDB → PostgreSQL) sin claves reales y sin consumir cuota de ningún servicio.
// Solo lo usa docker-compose.fake.yml; no forma parte del despliegue normal.
package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

func main() {
	port := os.Getenv("FAKE_PROVIDERS_PORT")
	if port == "" {
		port = "9090"
	}
	server := newServer()
	log.Printf("proveedores falsos (Groq y TMDB) escuchando en :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, server.routes()))
}

type film struct {
	ID       int
	Title    string
	Year     int
	Overview string
	Runtime  int
	Votes    int // vote_count que informa la búsqueda
	Genres   []int
	// Trailer: "" = sin tráiler; "official" o "unofficial".
	Trailer string
}

// catalog: las primeras películas son las "populares"; las del final son las que
// el Groq falso sugiere.
var catalog = []film{
	{603, "The Matrix", 1999, "Un hacker descubre que su realidad es una simulación.", 136, 8000, []int{28, 878}, "official"},
	{27205, "Inception", 2010, "Un ladrón de sueños recibe una última misión.", 148, 8000, []int{28, 878, 53}, "official"},
	{157336, "Interstellar", 2014, "Un grupo de astronautas viaja a través de un agujero de gusano.", 169, 8000, []int{12, 18, 878}, "official"},
	{155, "The Dark Knight", 2008, "Batman enfrenta al Joker en Gotham.", 152, 8000, []int{18, 28, 53}, "unofficial"},
	{335984, "Blade Runner 2049", 2017, "Un nuevo blade runner descubre un secreto enterrado.", 164, 8000, []int{878, 18}, "official"},
	{329865, "Arrival", 2016, "Una lingüista intenta comunicarse con visitantes extraterrestres.", 116, 8000, []int{18, 878, 9648}, "official"},
	{264660, "Ex Machina", 2015, "Un programador evalúa a una inteligencia artificial.", 108, 8000, []int{18, 878}, ""},
	{438631, "Dune", 2021, "Un joven heredero viaja al planeta desértico Arrakis.", 155, 8000, []int{878, 12}, "official"},
	{152601, "Her", 2013, "Un escritor solitario se enamora de un sistema operativo.", 126, 8000, []int{10749, 878, 18}, ""},
	{49047, "Gravity", 2013, "Dos astronautas quedan a la deriva en el espacio.", 91, 8000, []int{878, 53}, "official"},
	{17431, "Moon", 2009, "Un astronauta cerca del fin de su contrato en la Luna.", 97, 8000, []int{878, 18, 9648}, "official"},
	{1124, "The Prestige", 2006, "Dos magos rivales compiten por el mejor truco.", 130, 8000, []int{18, 9648, 878}, "unofficial"},
	{244786, "Whiplash", 2014, "Un joven baterista bajo la presión de un profesor implacable.", 107, 8000, []int{18}, "official"},
	{496243, "Parasite", 2019, "Una familia pobre se infiltra en una casa adinerada.", 133, 8000, []int{35, 53, 18}, "official"},
	// Duplicados homónimos del mismo año (para el sorteo del resolver) y una película
	// sin géneros en TMDB (para los géneros no verificables).
	{900001, "Gemelas", 2015, "Primera ficha homónima.", 90, 30, []int{18}, ""},
	{900002, "Gemelas", 2015, "Segunda ficha homónima.", 92, 32, []int{18}, ""},
	{900010, "Sin Género", 2018, "Película sin géneros informados.", 88, 500, []int{}, ""},
}

// suggestionOrder: candidatas del Groq falso, en orden de preferencia (por ID).
var suggestionOrder = []int{335984, 329865, 264660, 438631, 152601, 49047, 17431, 1124, 244786, 496243}

var genreNames = map[string]map[int]string{
	"es": {28: "Acción", 12: "Aventura", 35: "Comedia", 18: "Drama", 878: "Ciencia ficción", 27: "Terror", 10749: "Romance", 53: "Suspenso", 9648: "Misterio", 16: "Animación"},
	"en": {28: "Action", 12: "Adventure", 35: "Comedy", 18: "Drama", 878: "Science Fiction", 27: "Horror", 10749: "Romance", 53: "Thriller", 9648: "Mystery", 16: "Animation"},
}

var genreOrder = []int{28, 12, 16, 35, 18, 27, 10749, 878, 53, 9648}

type server struct {
	mu         sync.Mutex
	seen       map[string]int // veces que se vio cada prompt con un comportamiento de prueba
	lastPrompt string
	calls      map[string]int // llamadas recibidas por endpoint (GET /debug/stats)
}

func newServer() *server { return &server{seen: map[string]int{}, calls: map[string]int{}} }

func (s *server) count(name string) {
	s.mu.Lock()
	s.calls[name]++
	s.mu.Unlock()
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /openai/v1/chat/completions", s.chat)
	mux.HandleFunc("GET /3/movie/popular", s.popular)
	mux.HandleFunc("GET /3/search/movie", s.search)
	mux.HandleFunc("GET /3/genre/movie/list", s.genres)
	mux.HandleFunc("GET /3/movie/{id}", s.detail)
	mux.HandleFunc("GET /debug/stats", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		writeJSON(w, http.StatusOK, s.calls)
	})
	mux.HandleFunc("GET /debug/last-prompt", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		io.WriteString(w, s.lastPrompt)
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func authorized(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(r.Header.Get("Authorization")) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"message": "Invalid API Key"}})
		return false
	}
	return true
}

// ---- TMDB falso ----

func pageOf(films []film) map[string]any {
	results := make([]map[string]any, 0, len(films))
	for _, f := range films {
		results = append(results, map[string]any{
			"id": f.ID, "title": f.Title, "original_title": f.Title, "poster_path": posterPath(f), "vote_count": f.Votes,
			"overview": f.Overview, "release_date": fmt.Sprintf("%d-06-15", f.Year), "genre_ids": f.Genres,
		})
	}
	return map[string]any{"page": 1, "total_pages": 1, "total_results": len(results), "results": results}
}

func posterPath(f film) string { return fmt.Sprintf("/fake%d.jpg", f.ID) }

func (s *server) popular(w http.ResponseWriter, r *http.Request) {
	s.count("popular")
	if authorized(w, r) {
		writeJSON(w, http.StatusOK, pageOf(catalog[:8]))
	}
}

func (s *server) search(w http.ResponseWriter, r *http.Request) {
	s.count("search")
	if !authorized(w, r) {
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	var found []film
	for _, f := range catalog {
		if strings.Contains(strings.ToLower(f.Title), query) {
			found = append(found, f)
		}
	}
	writeJSON(w, http.StatusOK, pageOf(found))
}

func languageOf(r *http.Request) string {
	if strings.HasPrefix(r.URL.Query().Get("language"), "en") {
		return "en"
	}
	return "es"
}

func (s *server) genres(w http.ResponseWriter, r *http.Request) {
	s.count("genres_" + languageOf(r))
	if !authorized(w, r) {
		return
	}
	names := genreNames[languageOf(r)]
	list := make([]map[string]any, 0, len(genreOrder))
	for _, id := range genreOrder {
		list = append(list, map[string]any{"id": id, "name": names[id]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"genres": list})
}

func (s *server) detail(w http.ResponseWriter, r *http.Request) {
	s.count("detail")
	if !authorized(w, r) {
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	for _, f := range catalog {
		if f.ID != id {
			continue
		}
		names := genreNames[languageOf(r)]
		genres := make([]map[string]any, 0, len(f.Genres))
		for _, g := range f.Genres {
			genres = append(genres, map[string]any{"id": g, "name": names[g]})
		}
		videos := []map[string]any{{"key": "TEASER00001", "name": "Teaser", "site": "YouTube", "type": "Teaser", "official": true}}
		switch f.Trailer {
		case "official":
			videos = append(videos, map[string]any{"key": "OFFICIAL" + strconv.Itoa(f.ID%1000) + "Z", "name": "Tráiler oficial", "site": "YouTube", "type": "Trailer", "official": true})
		case "unofficial":
			videos = append(videos, map[string]any{"key": "FAN" + strconv.Itoa(f.ID%1000) + "TRAILER", "name": "Tráiler de fans", "site": "YouTube", "type": "Trailer", "official": false})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id": f.ID, "title": f.Title, "overview": f.Overview, "poster_path": posterPath(f),
			"release_date": fmt.Sprintf("%d-06-15", f.Year), "runtime": f.Runtime, "genres": genres,
			"videos": map[string]any{"results": videos},
		})
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]any{"status_message": "The resource you requested could not be found."})
}

// ---- Groq falso ----

type chatRequest struct {
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

// chat responde como Groq. Comportamientos de prueba, activados por texto en la
// nota de la solicitud (la nota llega al prompt de usuario):
//
//	#429      -> 429 con Retry-After: 1 la primera vez; luego responde bien.
//	#500      -> 503 la primera vez; luego responde bien (muestra RETRYING).
//	#slow     -> tarda 6 segundos (muestra PROCESSING).
//	#invalid  -> clave inválida: 401 siempre (error definitivo, termina FAILED).
//	#unknown  -> sugiere una película que TMDB no conoce (no se puede resolver).
//	#twins    -> sugiere "Gemelas" (2015), que TMDB tiene dos veces (indistinguibles).
//	#stubborn -> sugiere SIEMPRE "Blade Runner 2049" (2017), aunque figure como vista,
//	             favorita o "no me interesa" en el prompt: comprueba que el backend
//	             excluye por su cuenta, sin depender de que el modelo obedezca.
//	#forgetful -> ignora la lista de "Me interesa" del prompt (pero respeta favoritas, vistas
//	             y las ya descartadas): comprueba que el backend excluye por su cuenta las
//	             películas de interés y pide otra.
//	#nogenre  -> sugiere "Sin Género" (2018), que TMDB informa sin géneros; si ya se
//	             descartó (figura entre comillas en el prompt) sugiere una normal.
//
// Además imita a un modelo que obedece la petición del usuario cuando nombra una
// película del catálogo: "quiero ver X" (o solo "X") sugiere X con
// direct_request=true, "algo parecido a X" sugiere otra distinta y "no quiero X"
// la evita. Sin una película del catálogo en la petición usa el orden habitual.
func (s *server) chat(w http.ResponseWriter, r *http.Request) {
	s.count("chat")
	if !authorized(w, r) {
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"message": "invalid request"}})
		return
	}
	var system, user string
	for _, m := range req.Messages {
		switch m.Role {
		case "system":
			system = m.Content
		case "user":
			user = m.Content
		}
	}
	s.mu.Lock()
	s.lastPrompt = "SYSTEM:\n" + system + "\n\nUSER:\n" + user
	s.mu.Unlock()

	switch {
	case strings.Contains(user, "#invalid"):
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]string{"message": "Invalid API Key"}})
		return
	case strings.Contains(user, "#429") && s.firstTime("429", user):
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": map[string]string{"message": "Rate limit reached"}})
		return
	case strings.Contains(user, "#500") && s.firstTime("500", user):
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]string{"message": "Service unavailable"}})
		return
	case strings.Contains(user, "#slow"):
		time.Sleep(6 * time.Second)
	}

	title, year := "Película Inexistente Uno", 1901
	direct := false
	switch {
	case strings.Contains(user, "#unknown"):
	case strings.Contains(user, "#twins"):
		title, year = "Gemelas", 2015
	case strings.Contains(user, "#stubborn"):
		title, year = "Blade Runner 2049", 2017
	case strings.Contains(user, "#nogenre") && !strings.Contains(user, `"Sin Género"`):
		title, year = "Sin Género", 2018
	case strings.Contains(user, "#forgetful"):
		title, year = pickSuggestion(withoutInterestedLine(user))
	default:
		if t, y, ok := suggestionFromNote(user); ok {
			title, year, direct = t, y, true
		} else {
			title, year = pickSuggestion(user)
		}
	}
	content, _ := json.Marshal(map[string]any{
		"title": title, "release_year": year, "reasoning": reasoningFor(system, user, title),
		"direct_request": direct,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": string(content)}, "finish_reason": "stop"}},
	})
}

// firstTime devuelve true solo la primera vez que se ve un prompt con ese
// comportamiento (así la solicitud se recupera en el reintento).
func (s *server) firstTime(behavior, prompt string) bool {
	h := fnv.New64a()
	h.Write([]byte(behavior + prompt))
	key := strconv.FormatUint(h.Sum64(), 16)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[key]++
	return s.seen[key] == 1
}

// pickSuggestion elige la primera candidata cuyo título no figure entre las
// favoritas del prompt (van entre comillas, una por línea).
func pickSuggestion(user string) (string, int) {
	lists := withoutNote(user)
	note := words(noteOf(user))
	for _, id := range suggestionOrder {
		for _, f := range catalog {
			if f.ID == id && !strings.Contains(lists, `"`+f.Title+`"`) && !negatedOrSimilar(note, f.Title) {
				return f.Title, f.Year
			}
		}
	}
	return catalog[0].Title, catalog[0].Year
}

// notePrefix es el encabezado con que el prompt real presenta la petición.
const notePrefix = "Petición actual del usuario"

// noteOf extrae el texto de la petición del prompt de usuario ("" si no hay).
func noteOf(user string) string {
	for _, line := range strings.Split(user, "\n") {
		if !strings.HasPrefix(line, notePrefix) {
			continue
		}
		if i := strings.Index(line, "): "); i >= 0 {
			var note string
			if err := json.Unmarshal([]byte(strings.TrimSpace(line[i+3:])), &note); err == nil {
				return note
			}
		}
	}
	return ""
}

// withoutNote quita del prompt la línea de la petición: el texto del usuario va
// entre comillas y no debe confundirse con una lista de favoritas.
func withoutNote(user string) string {
	var kept []string
	for _, line := range strings.Split(user, "\n") {
		if !strings.HasPrefix(line, notePrefix) {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// withoutInterestedLine quita la línea de películas de interés del prompt.
func withoutInterestedLine(user string) string {
	var kept []string
	for _, line := range strings.Split(user, "\n") {
		if !strings.HasPrefix(line, "Películas que le interesan") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// negatedOrSimilar indica si la petición menciona la película precedida de una
// negación o de "parecido a": en ambos casos un modelo obediente no la sugiere.
func negatedOrSimilar(note []string, title string) bool {
	i := indexOfWords(note, words(title))
	if i < 0 {
		return false
	}
	for _, w := range note[max(0, i-4):i] {
		switch w {
		case "no", "sin", "not", "without", "avoid", "evita", "parecido", "parecida", "como", "similar", "like":
			return true
		}
	}
	return false
}

func words(text string) []string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Fields(b.String())
}

func indexOfWords(haystack, needle []string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if strings.Join(haystack[i:i+len(needle)], " ") == strings.Join(needle, " ") {
			return i
		}
	}
	return -1
}

// suggestionFromNote imita a un modelo obediente: si la petición nombra una
// película del catálogo sin negación ni "parecido a", la sugiere. Las películas
// que figuran entre las favoritas del prompt no se sugieren.
func suggestionFromNote(user string) (string, int, bool) {
	note := words(noteOf(user))
	if len(note) == 0 {
		return "", 0, false
	}
	// Una película solo guardada en "Me interesa" sí puede pedirse de forma
	// directa; favoritas, vistas y "no me interesa" no.
	lists := withoutInterestedLine(withoutNote(user))
	for _, f := range catalog {
		if indexOfWords(note, words(f.Title)) < 0 || strings.Contains(lists, `"`+f.Title+`"`) {
			continue
		}
		if !negatedOrSimilar(note, f.Title) {
			return f.Title, f.Year, true
		}
	}
	return "", 0, false
}

// reasoningFor arma una explicación que deja a la vista lo que llegó al prompt
// (ánimo y duración), para poder comprobarlo desde la interfaz.
func reasoningFor(system, user, title string) string {
	english := strings.Contains(system, "explica en inglés")
	var extras []string
	for _, line := range strings.Split(user, "\n") {
		switch {
		case strings.HasPrefix(line, "Ánimo buscado ahora"):
			// "...preferencia permanente): alegre: que deje..." -> "alegre"
			if i := strings.Index(line, "): "); i >= 0 {
				label := line[i+3:]
				extras = append(extras, strings.SplitN(label, ":", 2)[0])
			}
		case strings.HasPrefix(line, "Duración buscada: "):
			extras = append(extras, strings.TrimPrefix(line, "Duración buscada: "))
		}
	}
	if note := noteOf(user); note != "" {
		extras = append(extras, "petición: "+note)
	}
	detail := ""
	if len(extras) > 0 {
		detail = " (" + strings.Join(extras, "; ") + ")"
	}
	if english {
		return "[fake] " + title + " matches your taste" + detail + "."
	}
	return "[falso] " + title + " encaja con tus gustos" + detail + "."
}
