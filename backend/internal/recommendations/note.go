package recommendations

import "slices"

// negationWindow es cuántas palabras antes del título se buscan para detectar
// una negación ("no quiero ver Barbie", "sin Barbie").
const negationWindow = 4

// negationCues son palabras que, justo antes de un título, indican que el
// usuario quiere evitarlo. Es una lista corta y conservadora (español e inglés,
// ya normalizadas: sin signos ni mayúsculas): prefiere no detectar una negación
// dudosa antes que descartar una recomendación legítima como "algo como Barbie,
// pero sin terror".
var negationCues = []string{
	"no", "sin", "ni", "nada", "evita", "evitar", "evites", "excepto", "salvo",
	"not", "without", "avoid", "except", "never", "nor", "don",
	// "t" es lo que queda de "don't", "won't" o "can't" tras normalizar.
	"t",
}

// noteExcludesTitle indica si la petición del usuario pide, de forma explícita,
// NO recibir una película con alguno de los títulos dados. Es solo una red de
// seguridad sobre lo que el modelo ya debería respetar: ante una sugerencia que
// contradice un "no quiero X" claro, el resolver la rechaza y se pide otra.
// Nunca decide qué recomendar ni busca la petición como título exacto.
func noteExcludesTitle(note string, titles ...string) bool {
	words := normalizedWords(note)
	if len(words) == 0 {
		return false
	}
	for _, title := range titles {
		target := normalizedWords(title)
		if len(target) == 0 {
			continue
		}
		for i := 0; i+len(target) <= len(words); i++ {
			if !slices.Equal(words[i:i+len(target)], target) {
				continue
			}
			for _, w := range words[max(0, i-negationWindow):i] {
				if slices.Contains(negationCues, w) {
					return true
				}
			}
		}
	}
	return false
}

func normalizedWords(text string) []string {
	return splitWords(normalizeTitle(text))
}

func splitWords(normalized string) []string {
	if normalized == "" {
		return nil
	}
	var words []string
	start := 0
	for i := 0; i <= len(normalized); i++ {
		if i == len(normalized) || normalized[i] == ' ' {
			if i > start {
				words = append(words, normalized[start:i])
			}
			start = i + 1
		}
	}
	return words
}
