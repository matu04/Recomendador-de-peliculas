package recommendations

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxNoteRunes coincide con el CHECK de la tabla.
const maxNoteRunes = 300

// Listas cerradas: el ánimo y la duración nunca son texto libre, así que no
// pueden usarse para inyectar instrucciones en el prompt.
var (
	validMoods     = map[string]bool{"fun": true, "tense": true, "emotional": true, "thoughtful": true, "relaxed": true, "adventurous": true}
	validDurations = map[string]bool{"short": true, "medium": true, "long": true}
	validLocales   = map[string]bool{"es": true, "en": true}
)

// DefaultLocale es el idioma de la explicación cuando el cliente no indica uno.
const DefaultLocale = "es"

// ErrInvalidParams envuelve el motivo concreto (en español) de un rechazo.
var ErrInvalidParams = errors.New("parámetros de la solicitud inválidos")

// RequestParams son los parámetros opcionales de una solicitud. Los strings
// vacíos significan "sin preferencia" (excepto Locale, que siempre tiene valor
// una vez normalizado).
type RequestParams struct {
	Mood     string
	Duration string
	Note     string
	Locale   string
}

// normalize valida los parámetros y devuelve la versión limpia.
func (p RequestParams) normalize() (RequestParams, error) {
	p.Mood = strings.TrimSpace(p.Mood)
	p.Duration = strings.TrimSpace(p.Duration)
	p.Locale = strings.ToLower(strings.TrimSpace(p.Locale))
	p.Note = strings.TrimSpace(p.Note)

	if p.Mood != "" && !validMoods[p.Mood] {
		return RequestParams{}, invalidParams("ánimo no soportado")
	}
	if p.Duration != "" && !validDurations[p.Duration] {
		return RequestParams{}, invalidParams("duración no soportada")
	}
	if p.Locale == "" {
		p.Locale = DefaultLocale
	}
	if !validLocales[p.Locale] {
		return RequestParams{}, invalidParams("idioma no soportado")
	}
	if utf8.RuneCountInString(p.Note) > maxNoteRunes {
		return RequestParams{}, invalidParams(fmt.Sprintf("la petición adicional supera los %d caracteres", maxNoteRunes))
	}
	for _, r := range p.Note {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return RequestParams{}, invalidParams("la petición adicional contiene caracteres no permitidos")
		}
	}
	return p, nil
}

func invalidParams(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidParams, reason)
}
