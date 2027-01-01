package api

import (
	"context"
	"sync"
)

// turns lets one caller at a time through for each key, and keeps nothing for
// a key nobody is using. The zero value is ready.
type turns struct {
	mu       sync.Mutex
	keys     map[string]*turn
	closed   map[string]int // keys that get no turn (accounts that may be gone), with the closing that did it
	closings int
}

type turn struct {
	held    chan struct{}
	waiting int // callers holding or waiting for it
}

// close gives no more turns to key, also to callers already waiting for one.
func (t *turns) close(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed == nil {
		t.closed = map[string]int{}
	}
	t.closings++
	t.closed[key] = t.closings
}

// closing says which close of key still holds, 0 when it is open.
func (t *turns) closing(key string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed[key]
}

// reopen undoes that closing of key, and no later one.
func (t *turns) reopen(key string, closing int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed[key] == closing {
		delete(t.closed, key)
	}
}

// take waits for the turn of key, until ctx ends. It gives back how to hand
// the turn on, and no turn for a closed key.
func (t *turns) take(ctx context.Context, key string) (done func(), ok bool) {
	t.mu.Lock()
	if t.keys == nil {
		t.keys = map[string]*turn{}
	}
	k := t.keys[key]
	if k == nil {
		k = &turn{held: make(chan struct{}, 1)}
		t.keys[key] = k
	}
	k.waiting++
	t.mu.Unlock()

	leave := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if k.waiting--; k.waiting == 0 {
			delete(t.keys, key)
		}
	}
	select {
	case k.held <- struct{}{}:
		done = func() { <-k.held; leave() }
		if t.closing(key) != 0 {
			done()
			return nil, false
		}
		return done, true
	case <-ctx.Done():
		leave()
		return nil, false
	}
}
