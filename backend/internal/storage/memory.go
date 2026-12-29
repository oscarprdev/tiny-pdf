package storage

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrFull is returned when a Memory has no room for a file.
var ErrFull = errors.New("storage: full")

// Memory keeps files in memory, up to a total size. It holds the files of one
// guest request and is dropped with it, so nothing of theirs is persisted.
type Memory struct {
	mu      sync.Mutex
	objects map[string][]byte
	size    int
	limit   int
	full    bool
}

// NewMemory makes an empty Memory for up to limit bytes.
func NewMemory(limit int) *Memory {
	return &Memory{objects: map[string][]byte{}, limit: limit}
}

func (m *Memory) Name() string { return "memory" }

// Full tells whether a file was ever refused for lack of room.
func (m *Memory) Full() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.full
}

func (m *Memory) List(_ context.Context, prefix string) ([]Object, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Object{}
	for key, data := range m.objects {
		if strings.HasPrefix(key, prefix) {
			out = append(out, Object{Key: key, Size: int64(len(data)), Updated: time.Now()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.objects[key]
	if !ok {
		return nil, ErrNotFound
	}
	return data, nil
}

func (m *Memory) Put(_ context.Context, key string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	size := m.size - len(m.objects[key]) + len(data)
	if size > m.limit {
		m.full = true
		return ErrFull
	}
	// No spare capacity: appending to what Get returns must copy it.
	m.objects[key], m.size = data[:len(data):len(data)], size
	return nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.objects[key]
	if !ok {
		return ErrNotFound
	}
	m.size -= len(data)
	delete(m.objects, key)
	return nil
}
