package recommendations

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestParseSuggestion_Valid(t *testing.T) {
	got, err := parseSuggestion(`{"title":"  Blade Runner  ","release_year":1982,"reasoning":" Comparte la ciencia ficción noir. "}`)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	want := Suggestion{Title: "Blade Runner", ReleaseYear: 1982, Reasoning: "Comparte la ciencia ficción noir."}
	if got != want {
		t.Fatalf("esperado %+v, fue %+v", want, got)
	}
}

func TestParseSuggestion_YearBoundaries(t *testing.T) {
	nextYear := time.Now().Year() + 1
	valid := []int{minReleaseYear, 1999, nextYear}
	for _, year := range valid {
		content := fmt.Sprintf(`{"title":"X","release_year":%d,"reasoning":"r"}`, year)
		if _, err := parseSuggestion(content); err != nil {
			t.Errorf("año %d debería ser válido: %v", year, err)
		}
	}
	invalid := []int{minReleaseYear - 1, 0, -5, nextYear + 1, 3000}
	for _, year := range invalid {
		content := fmt.Sprintf(`{"title":"X","release_year":%d,"reasoning":"r"}`, year)
		if _, err := parseSuggestion(content); !errors.Is(err, ErrInvalidSuggestion) {
			t.Errorf("año %d debería rechazarse con ErrInvalidSuggestion, fue %v", year, err)
		}
	}
}

func TestParseSuggestion_Invalid(t *testing.T) {
	longTitle := strings.Repeat("a", maxSuggestionTitleRunes+1)
	longReasoning := strings.Repeat("a", maxReasoningRunes+1)

	cases := map[string]string{
		"vacío":                     ``,
		"no es JSON":                `no soy json`,
		"array en vez de objeto":    `[{"title":"X","release_year":1999,"reasoning":"r"}]`,
		"falta title":               `{"release_year":1999,"reasoning":"r"}`,
		"falta release_year":        `{"title":"X","reasoning":"r"}`,
		"falta reasoning":           `{"title":"X","release_year":1999}`,
		"title null":                `{"title":null,"release_year":1999,"reasoning":"r"}`,
		"campo extra":               `{"title":"X","release_year":1999,"reasoning":"r","tmdb_movie_id":603}`,
		"campo extra poster_path":   `{"title":"X","release_year":1999,"reasoning":"r","poster_path":"/a.jpg"}`,
		"title vacío":               `{"title":"","release_year":1999,"reasoning":"r"}`,
		"title solo espacios":       `{"title":"   ","release_year":1999,"reasoning":"r"}`,
		"reasoning vacío":           `{"title":"X","release_year":1999,"reasoning":""}`,
		"reasoning solo espacios":   `{"title":"X","release_year":1999,"reasoning":"  "}`,
		"title demasiado largo":     `{"title":"` + longTitle + `","release_year":1999,"reasoning":"r"}`,
		"reasoning demasiado largo": `{"title":"X","release_year":1999,"reasoning":"` + longReasoning + `"}`,
		"title con salto de línea":  `{"title":"A\nB","release_year":1999,"reasoning":"r"}`,
		"year como string":          `{"title":"X","release_year":"1999","reasoning":"r"}`,
		"year decimal":              `{"title":"X","release_year":1999.5,"reasoning":"r"}`,
		"dos objetos JSON":          `{"title":"X","release_year":1999,"reasoning":"r"}{"title":"Y"}`,
		"texto después del objeto":  `{"title":"X","release_year":1999,"reasoning":"r"} gracias`,
		"json envuelto en markdown": "```json\n{\"title\":\"X\",\"release_year\":1999,\"reasoning\":\"r\"}\n```",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := parseSuggestion(content)
			if !errors.Is(err, ErrInvalidSuggestion) {
				t.Fatalf("se esperaba ErrInvalidSuggestion, fue %v (resultado %+v)", err, got)
			}
		})
	}
}

func TestParseSuggestion_LengthLimitsAreInRunes(t *testing.T) {
	// Exactamente en el límite, con caracteres de más de un byte: válido.
	title := strings.Repeat("é", maxSuggestionTitleRunes)
	reasoning := strings.Repeat("ñ", maxReasoningRunes)
	content := fmt.Sprintf(`{"title":%q,"release_year":1999,"reasoning":%q}`, title, reasoning)
	if _, err := parseSuggestion(content); err != nil {
		t.Fatalf("los límites se cuentan en runas, no en bytes: %v", err)
	}
}

func TestParseSuggestion_ErrorNeverEchoesModelContent(t *testing.T) {
	secret := "CONTENIDO-SENSIBLE-DEL-MODELO"
	_, err := parseSuggestion(`{"title":"` + secret + `","release_year":1,"reasoning":"r"}`)
	if err == nil {
		t.Fatal("se esperaba error por año fuera de rango")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("el error no debe incluir contenido del modelo: %v", err)
	}
}

func TestSuggestionSchema_IsStrictCompatible(t *testing.T) {
	var schema struct {
		Type                 string                     `json:"type"`
		Properties           map[string]json.RawMessage `json:"properties"`
		Required             []string                   `json:"required"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	if err := json.Unmarshal(suggestionSchema, &schema); err != nil {
		t.Fatalf("el schema no es JSON válido: %v", err)
	}
	if schema.Type != "object" {
		t.Fatalf("type esperado object, fue %q", schema.Type)
	}
	// strict:true exige todas las propiedades en required y
	// additionalProperties:false.
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatal("additionalProperties debe ser false")
	}
	if len(schema.Properties) != 4 || len(schema.Required) != 4 {
		t.Fatalf("se esperaban 4 propiedades, todas required: %v / %v", schema.Properties, schema.Required)
	}
	for _, name := range []string{"title", "release_year", "reasoning", "direct_request"} {
		if _, ok := schema.Properties[name]; !ok {
			t.Errorf("falta la propiedad %q", name)
		}
	}
	// El modelo no debe poder generar identificadores de TMDB.
	for _, forbidden := range []string{"tmdb_movie_id", "poster_path"} {
		if _, ok := schema.Properties[forbidden]; ok {
			t.Errorf("el schema no debe incluir %q", forbidden)
		}
	}
}
