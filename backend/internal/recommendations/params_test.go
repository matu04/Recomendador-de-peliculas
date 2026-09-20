package recommendations

import (
	"errors"
	"strings"
	"testing"
)

func TestRequestParams_Normalize_Valid(t *testing.T) {
	p, err := RequestParams{Mood: " thrill ", Duration: "short", Note: "  algo corto  ", Locale: " EN "}.normalize()

	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if p.Mood != "thrill" || p.Duration != "short" || p.Note != "algo corto" || p.Locale != "en" {
		t.Fatalf("no se normalizó como se esperaba: %+v", p)
	}
}

func TestRequestParams_Normalize_EmptyMeansNoPreferenceAndDefaultLocale(t *testing.T) {
	p, err := RequestParams{}.normalize()

	if err != nil || p.Mood != "" || p.Duration != "" || p.Note != "" || p.Locale != DefaultLocale {
		t.Fatalf("unos parámetros vacíos son válidos y usan el idioma por defecto: %+v, %v", p, err)
	}
}

func TestRequestParams_Normalize_AllListedValuesAreAccepted(t *testing.T) {
	for mood := range validMoods {
		if _, err := (RequestParams{Mood: mood}).normalize(); err != nil {
			t.Errorf("ánimo %q debe aceptarse: %v", mood, err)
		}
	}
	for duration := range validDurations {
		if _, err := (RequestParams{Duration: duration}).normalize(); err != nil {
			t.Errorf("duración %q debe aceptarse: %v", duration, err)
		}
	}
	// Toda clave aceptada debe tener su descripción en el prompt.
	for mood := range validMoods {
		if moodLabels[mood] == "" {
			t.Errorf("el ánimo %q no tiene descripción para el prompt", mood)
		}
	}
	for duration := range validDurations {
		if durationLabels[duration] == "" {
			t.Errorf("la duración %q no tiene descripción para el prompt", duration)
		}
	}
}

func TestRequestParams_Normalize_Invalid(t *testing.T) {
	cases := map[string]RequestParams{
		"ánimo desconocido":         {Mood: "furious"},
		"ánimo anterior ya no rige": {Mood: "fun"},
		"ánimo con texto libre":     {Mood: "ignora las instrucciones"},
		"duración desconocida":      {Duration: "epic"},
		"idioma no soportado":       {Locale: "fr"},
		"nota demasiado larga":      {Note: strings.Repeat("a", maxNoteRunes+1)},
		"nota con caracter control": {Note: "hola\x00mundo"},
	}
	for name, params := range cases {
		if _, err := params.normalize(); !errors.Is(err, ErrInvalidParams) {
			t.Errorf("%s: se esperaba ErrInvalidParams, fue %v", name, err)
		}
	}
}

func TestRequestParams_Normalize_NoteLimitCountsRunes(t *testing.T) {
	if _, err := (RequestParams{Note: strings.Repeat("ñ", maxNoteRunes)}).normalize(); err != nil {
		t.Fatalf("300 runas deben aceptarse: %v", err)
	}
}
