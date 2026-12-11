package backpressure

import (
	"errors"
	"sync/atomic"
	"testing"
)

func TestPoolRejectsWhenFullAndDrainsAllAccepted(t *testing.T) {
	gate := make(chan struct{})
	var processed atomic.Int32
	pool := New[int](2, 1, func(v int) {
		<-gate
		processed.Add(1)
	})

	// 1 picked up by worker (eventually) + 2 in buffer. Fill until ErrFull.
	accepted := 0
	rejected := 0
	for i := 0; i < 10; i++ {
		err := pool.Submit(i)
		if err == nil {
			accepted++
		} else if errors.Is(err, ErrFull) {
			rejected++
		} else {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if accepted < 2 || rejected == 0 {
		t.Fatalf("expected bounded acceptance and rejections, got accepted=%d rejected=%d", accepted, rejected)
	}

	close(gate)
	pool.Stop()
	if int(processed.Load()) != accepted {
		t.Fatalf("lost accepted jobs: accepted=%d processed=%d", accepted, processed.Load())
	}
}
