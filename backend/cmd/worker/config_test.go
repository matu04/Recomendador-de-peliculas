package main

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

// captureLogs redirige el logger estándar a un buffer durante el test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previousWriter, previousFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0) // sin timestamp: el mensaje se compara exacto
	t.Cleanup(func() {
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
	})
	return &buf
}

func TestGroqAndTMDBSecrets_AreTrimmed(t *testing.T) {
	t.Setenv("GROQ_API_KEY", "  gsk_clave\n")
	t.Setenv("TMDB_ACCESS_TOKEN", "\ttoken-tmdb \r\n")

	if got := groqAPIKey(); got != "gsk_clave" {
		t.Errorf("GROQ_API_KEY debe recortarse, fue %q", got)
	}
	if got := tmdbAccessToken(); got != "token-tmdb" {
		t.Errorf("TMDB_ACCESS_TOKEN debe recortarse, fue %q", got)
	}
}

func TestSecrets_UnsetAreEmpty(t *testing.T) {
	t.Setenv("GROQ_API_KEY", "")
	t.Setenv("TMDB_ACCESS_TOKEN", "   ")

	if groqAPIKey() != "" || tmdbAccessToken() != "" {
		t.Error("una variable vacía o solo con espacios debe dar cadena vacía (main falla al arrancar)")
	}
}

func TestGroqModel_DefaultAndOverride(t *testing.T) {
	t.Setenv("GROQ_MODEL", "")
	if got := groqModel(); got != "openai/gpt-oss-20b" {
		t.Errorf("default esperado openai/gpt-oss-20b, fue %q", got)
	}
	t.Setenv("GROQ_MODEL", " otro/modelo ")
	if got := groqModel(); got != "otro/modelo" {
		t.Errorf("el modelo configurado debe respetarse (recortado), fue %q", got)
	}
}

func TestPositiveIntEnv_DefaultsAndInvalidValues(t *testing.T) {
	cases := map[string]struct {
		value string
		want  int
	}{
		"sin definir":  {"", 10},
		"válido":       {"25", 25},
		"con espacios": {" 25 ", 25},
		"cero":         {"0", 10},
		"negativo":     {"-3", 10},
		"no numérico":  {"muchos", 10},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("GROQ_RATE_PER_MINUTE", c.value)
			captureLogs(t) // los valores inválidos advierten; se descarta la salida
			if got := groqRatePerMinute(); got != c.want {
				t.Errorf("GROQ_RATE_PER_MINUTE=%q: esperado %d, fue %d", c.value, c.want, got)
			}
		})
	}
}

func TestMaxAttempts_DefaultIsFour(t *testing.T) {
	captureLogs(t) // el valor inválido advierte; se descarta la salida
	t.Setenv("RECOMMENDATION_MAX_ATTEMPTS", "")
	if got := maxAttempts(); got != 4 {
		t.Errorf("default esperado 4, fue %d", got)
	}
	t.Setenv("RECOMMENDATION_MAX_ATTEMPTS", "6")
	if got := maxAttempts(); got != 6 {
		t.Errorf("valor configurado esperado 6, fue %d", got)
	}
	t.Setenv("RECOMMENDATION_MAX_ATTEMPTS", "-1")
	if got := maxAttempts(); got != 4 {
		t.Errorf("valor inválido debe caer al default 4, fue %d", got)
	}
}

// Un valor presente pero inválido usa el default Y advierte. La advertencia
// nombra la variable y el default, y nunca imprime el valor recibido.
func TestPositiveIntEnv_InvalidValue_WarnsWithoutPrintingTheValue(t *testing.T) {
	cases := map[string]string{
		"no numérico":    "abc",
		"con unidad":     "3s",
		"cero":           "0",
		"negativo":       "-3",
		"decimal":        "2.5",
		"parece secreto": "gsk_SUPER-SECRETO-123",
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("GROQ_RATE_PER_MINUTE", value)
			buf := captureLogs(t)

			if got := groqRatePerMinute(); got != 10 {
				t.Fatalf("debe usar el default 10, fue %d", got)
			}
			// El mensaje completo es exactamente este: nombra la variable y el
			// default, y por lo tanto no contiene el valor recibido.
			want := "advertencia: GROQ_RATE_PER_MINUTE no es un entero positivo; se usa el valor por defecto 10"
			if got := strings.TrimSpace(buf.String()); got != want {
				t.Errorf("advertencia inesperada.\nesperada: %q\nfue:      %q", want, got)
			}
			if strings.Contains(buf.String(), "SECRETO") {
				t.Errorf("la advertencia no debe imprimir el valor recibido: %q", buf.String())
			}
		})
	}
}

func TestPositiveIntEnv_ValidOrUnset_NoWarning(t *testing.T) {
	cases := map[string]string{"sin definir": "", "solo espacios": "   ", "válido": "25", "válido con espacios": " 25 "}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RECOMMENDATION_MAX_ATTEMPTS", value)
			buf := captureLogs(t)

			maxAttempts()
			if buf.Len() != 0 {
				t.Errorf("no debe advertir con un valor válido o sin definir: %q", buf.String())
			}
		})
	}
}

func TestMaxAttempts_InvalidValue_WarnsAndUsesDefault(t *testing.T) {
	t.Setenv("RECOMMENDATION_MAX_ATTEMPTS", "3s")
	buf := captureLogs(t)

	if got := maxAttempts(); got != 4 {
		t.Fatalf("debe usar el default 4, fue %d", got)
	}
	want := "advertencia: RECOMMENDATION_MAX_ATTEMPTS no es un entero positivo; se usa el valor por defecto 4"
	if got := strings.TrimSpace(buf.String()); got != want {
		t.Errorf("advertencia inesperada.\nesperada: %q\nfue:      %q", want, got)
	}
}

func TestCustomBaseURL_UnsetMeansOfficialURL(t *testing.T) {
	t.Setenv("GROQ_BASE_URL", "")

	if got := customBaseURL("GROQ_BASE_URL"); got != "" {
		t.Fatalf("sin variable se usa la URL oficial (cadena vacía), fue %q", got)
	}
}

func TestCustomBaseURL_ValidURLIsReturnedWithAVisibleWarning(t *testing.T) {
	logs := captureLogs(t)
	t.Setenv("TMDB_BASE_URL", " http://fakeproviders:9090/3 ")

	got := customBaseURL("TMDB_BASE_URL")

	if got != "http://fakeproviders:9090/3" {
		t.Fatalf("la URL debe devolverse recortada, fue %q", got)
	}
	if !strings.Contains(logs.String(), "ATENCIÓN: TMDB_BASE_URL personalizada") {
		t.Fatalf("una URL personalizada debe advertirse en el log: %q", logs.String())
	}
}
