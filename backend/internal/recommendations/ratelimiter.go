package recommendations

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"
)

// TokenBucket es un rate limiter local (en memoria) de tipo token bucket.
// Es una protección NUESTRA contra excedernos con el proveedor; no refleja
// el límite real de ninguna cuenta. Con un único worker alcanza un limiter en
// memoria; con varios haría falta coordinación compartida (fuera de alcance).
//
// Cada token equivale a `interval` de tiempo, y el bucket guarda el crédito
// como un time.Duration en vez de un contador de tokens fraccionarios. Así
// toda la aritmética es entera y determinista (sin errores de redondeo de
// float): un token cuesta `interval`, el crédito crece con el tiempo
// transcurrido y nunca supera `burst * interval`.
type TokenBucket struct {
	mu       sync.Mutex
	interval time.Duration // tiempo que tarda en regenerarse un token
	capacity time.Duration // crédito máximo: burst * interval
	credit   time.Duration // crédito actual, entre 0 y capacity
	last     time.Time     // última vez que se actualizó el crédito

	// Se inyectan solo para que los tests sean deterministas (sin esperar
	// tiempo real). En producción son time.Now y sleepContext.
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// NewTokenBucket crea un bucket que permite perMinute tokens por minuto con
// una ráfaga máxima de burst. Arranca lleno: el primer token está disponible
// de inmediato.
func NewTokenBucket(perMinute, burst int) (*TokenBucket, error) {
	if perMinute <= 0 {
		return nil, errors.New("el rate limiter requiere perMinute > 0")
	}
	if burst <= 0 {
		return nil, errors.New("el rate limiter requiere burst > 0")
	}
	interval := time.Minute / time.Duration(perMinute)
	if interval <= 0 {
		return nil, errors.New("perMinute es demasiado alto para el rate limiter")
	}
	if int64(burst) > math.MaxInt64/int64(interval) {
		return nil, errors.New("burst es demasiado alto para el rate limiter")
	}

	b := &TokenBucket{
		interval: interval,
		capacity: time.Duration(burst) * interval,
		now:      time.Now,
		sleep:    sleepContext,
	}
	b.credit = b.capacity
	b.last = b.now()
	return b, nil
}

// Wait bloquea hasta que hay un token disponible y lo consume. Devuelve el
// error del contexto si este termina antes; en ese caso no consume ningún
// token.
func (b *TokenBucket) Wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		wait := b.reserve()
		if wait == 0 {
			return nil
		}
		if err := b.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// reserve intenta consumir un token. Devuelve 0 si lo consumió, o cuánto
// falta para que haya uno disponible.
func (b *TokenBucket) reserve() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()

	now := b.now()
	if elapsed := now.Sub(b.last); elapsed > 0 {
		b.credit = min(b.capacity, b.credit+elapsed)
	}
	b.last = now

	if b.credit >= b.interval {
		b.credit -= b.interval
		return 0
	}
	return b.interval - b.credit
}

// sleepContext espera d o hasta que ctx termine, lo que ocurra primero. Es la
// única forma de esperar del paquete: nunca se duerme sin poder cancelar.
func sleepContext(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
