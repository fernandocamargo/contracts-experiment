// Package backpressure provides a bounded background worker pool that rejects new work when full
// and drains all accepted jobs cleanly on Stop() (Rule 17).
package backpressure

import (
	"sync"

	"github.com/fernandocamargo/contracts-experiment/arms/a/harness/kit/httpkit"
)

// ErrFull aliases httpkit.ErrOverloaded so httpkit.WriteError maps it to 503.
var ErrFull = httpkit.ErrOverloaded

// Pool processes items with a fixed number of workers and a bounded buffer.
type Pool[T any] struct {
	mu     sync.RWMutex
	closed bool
	queue  chan T
	wg     sync.WaitGroup
}

// New starts workers goroutines reading from a channel of size capacity.
func New[T any](capacity int, workers int, handle func(T)) *Pool[T] {
	if capacity < 1 {
		capacity = 1
	}
	if workers < 1 {
		workers = 1
	}
	p := &Pool[T]{
		queue: make(chan T, capacity),
	}
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for item := range p.queue {
				handle(item)
			}
		}()
	}
	return p
}

// Submit enqueues item without blocking. Returns ErrFull if the buffer is full or the pool is stopped.
func (p *Pool[T]) Submit(item T) error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		return ErrFull
	}
	select {
	case p.queue <- item:
		return nil
	default:
		return ErrFull
	}
}

// Stop stops accepting new work and waits until every accepted item has been processed.
func (p *Pool[T]) Stop() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	close(p.queue)
	p.mu.Unlock()
	p.wg.Wait()
}
