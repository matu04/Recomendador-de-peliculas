package profile

import (
	"errors"
	"strings"
	"testing"
)

func TestPreferences_Normalize_Valid(t *testing.T) {
	prefs, err := Preferences{
		FavoriteGenreIDs: []int{28, 12, 28}, // 28 duplicado: se ignora
		AvoidedGenreIDs:  []int{27},
		TasteDescription: "  Me gusta la ciencia ficción\ny los finales abiertos.  ",
	}.normalize()

	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(prefs.FavoriteGenreIDs) != 2 || prefs.FavoriteGenreIDs[0] != 28 || prefs.FavoriteGenreIDs[1] != 12 {
		t.Fatalf("los duplicados deben eliminarse conservando el orden: %v", prefs.FavoriteGenreIDs)
	}
	if prefs.TasteDescription != "Me gusta la ciencia ficción\ny los finales abiertos." {
		t.Fatalf("la descripción debe recortarse y conservar los saltos de línea: %q", prefs.TasteDescription)
	}
}

func TestPreferences_Normalize_EmptyIsValidAndNeverNil(t *testing.T) {
	prefs, err := Preferences{}.normalize()

	if err != nil {
		t.Fatalf("unas preferencias vacías son válidas, fue %v", err)
	}
	if prefs.FavoriteGenreIDs == nil || prefs.AvoidedGenreIDs == nil {
		t.Fatal("las listas no deben ser nil")
	}
}

func TestPreferences_Normalize_Invalid(t *testing.T) {
	tooMany := make([]int, maxGenresPerList+1)
	for i := range tooMany {
		tooMany[i] = i + 1
	}
	cases := map[string]Preferences{
		"id cero":                 {FavoriteGenreIDs: []int{0}},
		"id negativo":             {AvoidedGenreIDs: []int{-3}},
		"id absurdo":              {FavoriteGenreIDs: []int{maxGenreID + 1}},
		"demasiados géneros":      {FavoriteGenreIDs: tooMany},
		"solapamiento":            {FavoriteGenreIDs: []int{28, 12}, AvoidedGenreIDs: []int{12}},
		"descripción muy larga":   {TasteDescription: strings.Repeat("a", maxTasteDescriptionRunes+1)},
		"caracter de control":     {TasteDescription: "hola\x00mundo"},
		"retorno de carro suelto": {TasteDescription: "hola\rmundo"},
	}
	for name, prefs := range cases {
		if _, err := prefs.normalize(); !errors.Is(err, ErrInvalidPreferences) {
			t.Errorf("%s: se esperaba ErrInvalidPreferences, fue %v", name, err)
		}
	}
}

func TestPreferences_Normalize_DescriptionLimitCountsRunesNotBytes(t *testing.T) {
	// 500 caracteres multibyte ocupan más de 500 bytes y deben aceptarse.
	prefs := Preferences{TasteDescription: strings.Repeat("ñ", maxTasteDescriptionRunes)}

	if _, err := prefs.normalize(); err != nil {
		t.Fatalf("500 runas deben aceptarse, fue %v", err)
	}
}
