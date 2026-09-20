package recommendations

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"backend/internal/interests"
	"backend/internal/likes"
	"backend/internal/watched"
)

// Límites de validación de la salida del modelo. Aunque strict:true
// garantiza la estructura, no garantiza que los valores sean sensatos ni
// acotados: eso lo valida el backend.
const (
	maxSuggestionTitleRunes = 200
	maxReasoningRunes       = 500
	// minReleaseYear es el año de la primera película registrada. El máximo
	// se calcula al validar (año actual + 1, por estrenos ya anunciados).
	minReleaseYear = 1888
)

// ErrInvalidSuggestion indica que la salida del modelo no cumple el
// contrato esperado (JSON inválido, campos faltantes o extra, valores
// fuera de rango). El mensaje describe qué regla falló, nunca incluye el
// contenido devuelto por el modelo.
var ErrInvalidSuggestion = errors.New("salida del modelo inválida")

// SuggestionInput es todo lo que se le cuenta al modelo sobre el usuario y la
// solicitud actual. Los géneros van ya con su nombre (en el idioma de la solicitud). Todos los
// textos del usuario (títulos de favoritas, descripción, nota) son datos NO
// confiables: buildPrompt los sanitiza y los entrecomilla.
type SuggestionInput struct {
	Liked []likes.Like
	// Watched (con sus puntuaciones) y Feedback (opiniones sobre recomendaciones
	// anteriores) son señales de gusto: buildPrompt las acota y las convierte en
	// listas. Las exclusiones reales las aplica el resolver, no el prompt.
	Watched []watched.Watch
	// Interested es la colección "Me interesa" del usuario (películas que quiere
	// ver): señal positiva y, salvo pedido explícito, exclusión.
	Interested       []interests.Interest
	Feedback         []FeedbackEntry
	FavoriteGenres   []string
	AvoidedGenres    []string
	TasteDescription string
	Params           RequestParams

	// Rejected son títulos que ya se sugirieron en esta misma solicitud y se
	// descartaron (ya favoritos, sin resolver o de un género a evitar): se le
	// pide al modelo no repetirlos, para no gastar intentos en lo mismo.
	Rejected []string
}

// Suggestion es la película propuesta por el modelo. Todavía NO está
// resuelta contra TMDB: no tiene tmdb_movie_id ni poster_path, y por eso
// no es un Recommendation persistible.
type Suggestion struct {
	Title       string
	ReleaseYear int
	Reasoning   string
	// DirectRequest es lo que declara el modelo: la petición actual del usuario
	// pide ver exactamente esta película. Solo levanta la exclusión "ya guardada
	// como de interés"; favoritas, vistas y "no me interesa" nunca se levantan.
	DirectRequest bool
}

// rawSuggestion usa punteros para distinguir "campo ausente/null" de un
// valor cero legítimo.
type rawSuggestion struct {
	Title       *string `json:"title"`
	ReleaseYear *int    `json:"release_year"`
	Reasoning   *string `json:"reasoning"`
	// DirectRequest es opcional al leer (ausente = false) pero obligatorio en el
	// esquema estricto que se envía al modelo.
	DirectRequest *bool `json:"direct_request"`
}

// parseSuggestion decodifica y valida el content devuelto por el modelo.
func parseSuggestion(content string) (Suggestion, error) {
	dec := json.NewDecoder(strings.NewReader(content))
	dec.DisallowUnknownFields()

	var raw rawSuggestion
	if err := dec.Decode(&raw); err != nil {
		return Suggestion{}, fmt.Errorf("%w: JSON no válido para el esquema esperado", ErrInvalidSuggestion)
	}
	// Tras el objeto solo se tolera el final de la entrada.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Suggestion{}, fmt.Errorf("%w: contenido extra después del JSON", ErrInvalidSuggestion)
	}

	if raw.Title == nil || raw.ReleaseYear == nil || raw.Reasoning == nil {
		return Suggestion{}, fmt.Errorf("%w: falta algún campo obligatorio", ErrInvalidSuggestion)
	}

	title := strings.TrimSpace(*raw.Title)
	if title == "" {
		return Suggestion{}, fmt.Errorf("%w: title vacío", ErrInvalidSuggestion)
	}
	if utf8.RuneCountInString(title) > maxSuggestionTitleRunes {
		return Suggestion{}, fmt.Errorf("%w: title demasiado largo", ErrInvalidSuggestion)
	}
	if containsControl(title) {
		return Suggestion{}, fmt.Errorf("%w: title con caracteres de control", ErrInvalidSuggestion)
	}

	maxYear := time.Now().Year() + 1
	if *raw.ReleaseYear < minReleaseYear || *raw.ReleaseYear > maxYear {
		return Suggestion{}, fmt.Errorf("%w: release_year fuera de rango", ErrInvalidSuggestion)
	}

	reasoning := strings.TrimSpace(*raw.Reasoning)
	if reasoning == "" {
		return Suggestion{}, fmt.Errorf("%w: reasoning vacío", ErrInvalidSuggestion)
	}
	if utf8.RuneCountInString(reasoning) > maxReasoningRunes {
		return Suggestion{}, fmt.Errorf("%w: reasoning demasiado largo", ErrInvalidSuggestion)
	}

	direct := raw.DirectRequest != nil && *raw.DirectRequest
	return Suggestion{Title: title, ReleaseYear: *raw.ReleaseYear, Reasoning: reasoning, DirectRequest: direct}, nil
}

func containsControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

// suggestionSchema es el JSON Schema que se envía con strict:true. Es
// deliberadamente mínimo (tipos, required y additionalProperties:false,
// que es lo que el modo strict exige): las longitudes y rangos se validan
// en parseSuggestion, sin depender de qué keywords soporte el decodificador
// restringido del proveedor.
var suggestionSchema = json.RawMessage(bytes.TrimSpace([]byte(`{
  "type": "object",
  "properties": {
    "title": {"type": "string"},
    "release_year": {"type": "integer"},
    "reasoning": {"type": "string"},
    "direct_request": {"type": "boolean"}
  },
  "required": ["title", "release_year", "reasoning", "direct_request"],
  "additionalProperties": false
}`)))
