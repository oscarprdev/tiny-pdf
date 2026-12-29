package api

import (
	"context"
	"sync"
)

// turns lets one caller at a time through for each key, and keeps nothing for
// a key nobody is using. The zero value is ready.
type turns struct {
	mu   sync.Mutex
	keys map[string]*turn
}

type turn struct {
	held    chan struct{}
	waiting int // callers holding or waiting for it
}

// take waits for the turn of key, until ctx ends. It gives back how to hand
// the turn on.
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
		return func() { <-k.held; leave() }, true
	case <-ctx.Done():
		leave()
		return nil, false
	}
}
