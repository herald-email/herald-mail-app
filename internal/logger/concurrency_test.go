package logger

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestConcurrentCallbackReplacement(t *testing.T) {
	resetLoggerState(t)
	var deliveries atomic.Int64
	callback := func(level, message string) {
		if level != "WARN" || message != "sender=?????????" {
			t.Error("callback received unredacted or unexpected warning")
		}
		deliveries.Add(1)
	}
	SetLogCallback(callback)
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			SetLogCallback(callback)
		}
	})
	wg.Go(func() {
		for range 100 {
			Warn("sender=private@example.test")
		}
	})
	wg.Wait()
	if deliveries.Load() != 100 {
		t.Fatalf("got %d callbacks", deliveries.Load())
	}
	// Callback changes must be safe from inside a callback as well.
	SetLogCallback(func(_, _ string) { SetLogCallback(nil) })
	Info("last event")
}
