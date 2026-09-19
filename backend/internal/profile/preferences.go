package profile

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// maxGenresPerList acota cada lista de géneros (TMDB tiene menos de 20 géneros
	// de películas). Coincide con el CHECK de la tabla.
	maxGenresPerList = 20
	// maxGenreID descarta valores absurdos; no se valida contra la lista de TMDB
	// para no acoplar este módulo al catálogo.
	maxGenreID = 1_000_000
	// maxTasteDescriptionRunes coincide con el CHECK de la tabla.
	maxTasteDescriptionRunes = 500
)

// ErrInvalidPreferences envuelve el motivo concreto (en español) de un rechazo.
var ErrInvalidPreferences = errors.New("preferencias inválidas")

// Preferences son las preferencias cinematográficas del usuario. Son privadas:
// ningún endpoint las expone a otros usuarios.
type Preferences struct {
	FavoriteGenreIDs []int
	AvoidedGenreIDs  []int
	TasteDescription string
	UpdatedAt        time.Time
}

// normalize valida las preferencias y devuelve la versión limpia (géneros sin
// duplicados, descripción recortada). Nunca devuelve slices nil.
func (p Preferences) normalize() (Preferences, error) {
	favorite, err := normalizeGenres(p.FavoriteGenreIDs)
	if err != nil {
		return Preferences{}, err
	}
	avoided, err := normalizeGenres(p.AvoidedGenreIDs)
	if err != nil {
		return Preferences{}, err
	}
	for _, id := range favorite {
		for _, other := range avoided {
			if id == other {
				return Preferences{}, invalid("un género no puede ser a la vez preferido y a evitar")
			}
		}
	}

	description := strings.TrimSpace(p.TasteDescription)
	if utf8.RuneCountInString(description) > maxTasteDescriptionRunes {
		return Preferences{}, invalid(fmt.Sprintf("la descripción supera los %d caracteres", maxTasteDescriptionRunes))
	}
	for _, r := range description {
		// Se permiten saltos de línea y tabulaciones; el resto de caracteres de
		// control no tiene sentido en un texto libre.
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return Preferences{}, invalid("la descripción contiene caracteres no permitidos")
		}
	}

	return Preferences{FavoriteGenreIDs: favorite, AvoidedGenreIDs: avoided, TasteDescription: description}, nil
}

func normalizeGenres(ids []int) ([]int, error) {
	result := make([]int, 0, len(ids))
	seen := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || id > maxGenreID {
			return nil, invalid("identificador de género inválido")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	if len(result) > maxGenresPerList {
		return nil, invalid(fmt.Sprintf("se permiten como máximo %d géneros por lista", maxGenresPerList))
	}
	return result, nil
}

func invalid(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidPreferences, reason)
}
