package recommendations

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"
)

type translationRepository interface {
	ClaimTranslation(ctx context.Context, recommendationID uuid.UUID, language string) (TranslationSource, bool, error)
	CompleteTranslation(ctx context.Context, recommendationID uuid.UUID, language, reasoning string) error
	FailTranslation(ctx context.Context, recommendationID uuid.UUID, language string) error
}

type translationJobs interface {
	Claim(ctx context.Context, timeout time.Duration) (recommendationID uuid.UUID, language string, ok bool, err error)
}

type translator interface {
	Translate(ctx context.Context, text, from, to string) (string, error)
}

// TranslationProcessor traduce las explicaciones pedidas por la API. Corre en el
// proceso del worker, en su propia goroutine, y comparte el rate limiter de Groq
// con el Processor: las traducciones nunca superan el límite configurado. Traduce
// únicamente el texto guardado; no toca la película, el feedback ni el historial.
type TranslationProcessor struct {
	repo        translationRepository
	jobs        translationJobs
	translator  translator
	limiter     rateLimiter
	maxAttempts int
	sleep       func(ctx context.Context, d time.Duration) error
}

func NewTranslationProcessor(repo translationRepository, jobs translationJobs, tr translator, limiter rateLimiter, maxAttempts int) *TranslationProcessor {
	if maxAttempts <= 0 {
		maxAttempts = DefaultMaxAttempts
	}
	return &TranslationProcessor{repo: repo, jobs: jobs, translator: tr, limiter: limiter, maxAttempts: maxAttempts, sleep: sleepContext}
}

// Run procesa trabajos hasta que ctx se cancele.
func (p *TranslationProcessor) Run(ctx context.Context) {
	for ctx.Err() == nil {
		id, language, ok, err := p.jobs.Claim(ctx, claimTimeout)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("error leyendo la cola de traducciones: %v", err)
				_ = p.sleep(ctx, infraErrorBackoff)
			}
			continue
		}
		if !ok {
			continue
		}
		if err := p.process(ctx, id, language); err != nil && ctx.Err() == nil {
			log.Printf("error procesando la traducción de %s (%s): %v", id, language, err)
			_ = p.sleep(ctx, infraErrorBackoff)
		}
	}
}

// process traduce una explicación con reintentos limitados y backoff exponencial
// (respetando Retry-After). Un error de PostgreSQL se devuelve: la traducción queda
// PENDING y se vuelve a encolar más tarde.
func (p *TranslationProcessor) process(ctx context.Context, id uuid.UUID, language string) error {
	source, ok, err := p.repo.ClaimTranslation(ctx, id, language)
	if err != nil {
		return err
	}
	if !ok {
		return nil // duplicado o ya resuelta: nada que hacer
	}

	for attempt := 1; ; attempt++ {
		if err := p.limiter.Wait(ctx); err != nil {
			return err
		}
		text, err := p.translator.Translate(ctx, source.Reasoning, source.Language, language)
		if err == nil {
			return p.repo.CompleteTranslation(ctx, id, language, text)
		}
		if ctx.Err() != nil {
			return ctx.Err() // shutdown: queda PENDING
		}

		failure := classifyAttemptError(err)
		failure.log(id, attempt)
		if !failure.retryable || attempt >= p.maxAttempts {
			return p.repo.FailTranslation(ctx, id, language)
		}
		wait := max(retryBackoff(attempt), failure.retryAfter)
		log.Printf("traducción %s (%s): intento %d de %d falló (%s); se reintenta en %v",
			id, language, attempt, p.maxAttempts, failure.category, wait)
		if err := p.sleep(ctx, wait); err != nil {
			return err
		}
	}
}
