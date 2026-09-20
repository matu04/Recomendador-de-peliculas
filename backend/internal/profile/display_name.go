package profile

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxDisplayNameRunes es el largo máximo del nombre visible (en caracteres, no
// bytes). Lo repite el CHECK de PostgreSQL y el frontend.
const MaxDisplayNameRunes = 40

// ErrInvalidDisplayName indica un nombre visible que no cumple las reglas.
var ErrInvalidDisplayName = errors.New("nombre visible inválido: hasta 40 caracteres, sin saltos de línea ni caracteres de control")

// normalizeDisplayName valida y limpia el nombre visible. nil o vacío (tras
// quitar espacios) significan "sin nombre visible": se vuelve a mostrar el
// username. Se rechazan el UTF-8 inválido, los caracteres de control y de formato
// (invisibles, de dirección bidi, saltos de línea) y los nombres demasiado largos.
// El resto del texto se acepta tal cual: nunca se interpreta como HTML ni se envía
// a Groq.
func normalizeDisplayName(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	if !utf8.ValidString(*raw) {
		return nil, ErrInvalidDisplayName
	}
	for _, r := range *raw {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return nil, ErrInvalidDisplayName
		}
	}
	name := strings.Join(strings.Fields(*raw), " ") // sin espacios sobrantes
	if name == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(name) > MaxDisplayNameRunes {
		return nil, ErrInvalidDisplayName
	}
	return &name, nil
}
