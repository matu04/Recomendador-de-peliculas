package recommendations

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// fakeClock reemplaza al reloj real: sleep avanza el tiempo simulado en vez de
// esperar, así ningún test del limiter tarda tiempo real.
type fakeClock struct {
	current time.Time
	slept   []time.Duration
}

func newFakeClock() *fakeClock {
	return &fakeClock{current: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time { return c.current }

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.slept = append(c.slept, d)
	c.current = c.current.Add(d)
	return nil
}

func (c *fakeClock) Advance(d time.Duration) { c.current = c.current.Add(d) }

func newTestBucket(t *testing.T, perMinute, burst int) (*TokenBucket, *fakeClock) {
	t.Helper()
	clock := newFakeClock()
	b, err := NewTokenBucket(perMinute, burst)
	if err != nil {
		t.Fatalf("NewTokenBucket falló: %v", err)
	}
	b.now = clock.Now
	b.sleep = clock.Sleep
	b.last = clock.Now()
	return b, clock
}

func TestNewTokenBucket_InvalidConfig(t *testing.T) {
	cases := map[string][2]int{
		"perMinute cero":        {0, 1},
		"perMinute negativo":    {-5, 1},
		"burst cero":            {10, 0},
		"burst negativo":        {10, -1},
		"perMinute desmesurado": {int(time.Minute) + 1, 1}, // el intervalo daría 0 ns
		"burst que desborda":    {10, int(^uint(0) >> 1)},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if b, err := NewTokenBucket(c[0], c[1]); err == nil {
				t.Fatalf("se esperaba error de configuración, se creó %+v", b)
			}
		})
	}
}

func TestTokenBucket_FirstTokenIsImmediate(t *testing.T) {
	b, clock := newTestBucket(t, 10, 1)

	if err := b.Wait(context.Background()); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(clock.slept) != 0 {
		t.Fatalf("el primer token debe estar disponible sin esperar, esperó %v", clock.slept)
	}
}

// 10 por minuto = un token cada 6 s. Con burst 1, el segundo espera 6 s.
func TestTokenBucket_SecondTokenWaitsOneInterval(t *testing.T) {
	b, clock := newTestBucket(t, 10, 1)
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if err := b.Wait(ctx); err != nil {
			t.Fatalf("Wait #%d falló: %v", i+1, err)
		}
	}
	// El primero fue inmediato; el 2.º y el 3.º esperaron un intervalo cada uno.
	want := []time.Duration{6 * time.Second, 6 * time.Second}
	if !slices.Equal(clock.slept, want) {
		t.Fatalf("esperas esperadas %v, fueron %v", want, clock.slept)
	}
}

func TestTokenBucket_WaitsOnlyForTheMissingTime(t *testing.T) {
	b, clock := newTestBucket(t, 10, 1)
	ctx := context.Background()

	if err := b.Wait(ctx); err != nil { // consume el token inicial
		t.Fatal(err)
	}
	clock.Advance(4 * time.Second) // ya pasaron 4 de los 6 s
	if err := b.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if want := []time.Duration{2 * time.Second}; !slices.Equal(clock.slept, want) {
		t.Fatalf("debía esperar solo los 2 s que faltaban, esperó %v", clock.slept)
	}
}

func TestTokenBucket_TokenAvailableAfterInterval_NoWait(t *testing.T) {
	b, clock := newTestBucket(t, 10, 1)
	ctx := context.Background()

	if err := b.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	clock.Advance(6 * time.Second)
	if err := b.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if len(clock.slept) != 0 {
		t.Fatalf("pasado un intervalo completo no debe esperar, esperó %v", clock.slept)
	}
}

// Burst 1: aunque pase mucho tiempo, el crédito no se acumula más allá de un
// token, así que dos Wait seguidos siempre obligan a esperar en el segundo.
func TestTokenBucket_Burst1_DoesNotAccumulateBeyondOneToken(t *testing.T) {
	b, clock := newTestBucket(t, 10, 1)
	ctx := context.Background()

	clock.Advance(time.Hour)
	if err := b.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if len(clock.slept) != 0 {
		t.Fatalf("el primer token tras un descanso es inmediato: %v", clock.slept)
	}
	if err := b.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if want := []time.Duration{6 * time.Second}; !slices.Equal(clock.slept, want) {
		t.Fatalf("el segundo token debe esperar un intervalo completo, esperó %v", clock.slept)
	}
}

func TestTokenBucket_BurstAllowsThatManyImmediateTokens(t *testing.T) {
	b, clock := newTestBucket(t, 60, 3) // 1 token por segundo, ráfaga de 3
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if err := b.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(clock.slept) != 0 {
		t.Fatalf("una ráfaga de 3 permite 3 tokens sin esperar, esperó %v", clock.slept)
	}
	if err := b.Wait(ctx); err != nil { // el cuarto debe esperar 1 s
		t.Fatal(err)
	}
	if want := []time.Duration{time.Second}; !slices.Equal(clock.slept, want) {
		t.Fatalf("el cuarto token debe esperar 1 s, esperó %v", clock.slept)
	}
}

func TestTokenBucket_ContextAlreadyCanceled_ConsumesNoToken(t *testing.T) {
	b, clock := newTestBucket(t, 10, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := b.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}
	// El token inicial sigue disponible: la espera cancelada no lo consumió.
	if err := b.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(clock.slept) != 0 {
		t.Fatalf("el token no debió consumirse con el ctx cancelado, esperó %v", clock.slept)
	}
}

func TestTokenBucket_ContextCanceledWhileWaiting(t *testing.T) {
	b, _ := newTestBucket(t, 10, 1)
	ctx, cancel := context.WithCancel(context.Background())

	if err := b.Wait(ctx); err != nil { // consume el token inicial
		t.Fatal(err)
	}
	// La espera del segundo token cancela el contexto a mitad de camino.
	b.sleep = func(ctx context.Context, d time.Duration) error {
		cancel()
		return ctx.Err()
	}
	if err := b.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba context.Canceled, fue %v", err)
	}
}

// Con el sleep real, un contexto cancelado interrumpe la espera de inmediato
// (no espera los 6 s de un intervalo).
func TestTokenBucket_RealSleep_IsCancelable(t *testing.T) {
	b, err := NewTokenBucket(1, 1) // un token por minuto
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Wait(context.Background()); err != nil { // consume el inicial
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := b.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("se esperaba DeadlineExceeded, fue %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("la espera debió cortarse por el contexto, tardó %v", elapsed)
	}
}

func TestSleepContext(t *testing.T) {
	if err := sleepContext(context.Background(), 0); err != nil {
		t.Fatalf("una espera de cero no debe fallar: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepContext(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("con el ctx cancelado debe devolver el error de contexto, fue %v", err)
	}
}

// Una espera EN CURSO se interrumpe al cancelar el contexto. Determinista: la
// espera es de una hora, se cancela y se espera el resultado por un canal, sin
// plazos de tiempo real. Da igual si la goroutine ya llegó al select o todavía
// no: en ambos casos devuelve el error de contexto. El time.After solo es la
// red de seguridad que hace FALLAR el test si la cancelación se ignorara.
func TestSleepContext_InterruptsAnOngoingWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- sleepContext(ctx, time.Hour) }()

	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("se esperaba context.Canceled, fue %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("sleepContext ignoró la cancelación del contexto")
	}
}
