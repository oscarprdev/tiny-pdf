package api

import (
	"context"
	"sync"
)

// turns lets one caller at a time through for each key, and keeps nothing for
// a key nobody is using. The zero value is ready.
type turns struct {
	mu     sync.Mutex
	keys   map[string]*turn
	closed map[string]bool // keys that get no turn: accounts that may be gone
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
		t.closed = map[string]bool{}
	}
	t.closed[key] = true
}

// reopen undoes close.
func (t *turns) reopen(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.closed, key)
}

func (t *turns) isClosed(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed[key]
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
		if t.isClosed(key) {
			done()
			return nil, false
		}
		return done, true
	case <-ctx.Done():
		leave()
		return nil, false
	}
}
