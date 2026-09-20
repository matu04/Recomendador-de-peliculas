package recommendations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const translationPendingKey = "recommendations:translations:pending"

// TranslationQueue es la cola Redis de traducciones de explicaciones. Es distinta
// de la de recomendaciones para no mezclar ambos trabajos, y más simple: no hay
// lista "processing" porque PostgreSQL es la fuente de verdad. Si un mensaje se
// pierde, la traducción queda PENDING y EnsureTranslations la vuelve a encolar.
type TranslationQueue struct {
	client *redis.Client
	key    string
}

func NewTranslationQueue(client *redis.Client) *TranslationQueue {
	return &TranslationQueue{client: client, key: translationPendingKey}
}

// Enqueue agrega un trabajo "recommendation_id|idioma".
func (q *TranslationQueue) Enqueue(ctx context.Context, recommendationID uuid.UUID, language string) error {
	if err := q.client.RPush(ctx, q.key, recommendationID.String()+"|"+language).Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrQueue, err)
	}
	return nil
}

// Claim espera hasta timeout un trabajo. ok=false (sin error) si no había ninguno.
// Un mensaje con formato inválido se descarta (ya salió de la lista) y se informa.
func (q *TranslationQueue) Claim(ctx context.Context, timeout time.Duration) (recommendationID uuid.UUID, language string, ok bool, err error) {
	res, err := q.client.BLPop(ctx, timeout, q.key).Result()
	if errors.Is(err, redis.Nil) {
		return uuid.Nil, "", false, nil
	}
	if err != nil {
		return uuid.Nil, "", false, fmt.Errorf("%w: %v", ErrQueue, err)
	}
	// res = [clave, valor]
	idText, language, found := strings.Cut(res[1], "|")
	id, parseErr := uuid.Parse(idText)
	if !found || parseErr != nil || !validLocales[language] {
		return uuid.Nil, "", false, fmt.Errorf("%w: mensaje de traducción inválido, descartado", ErrQueue)
	}
	return id, language, true, nil
}
