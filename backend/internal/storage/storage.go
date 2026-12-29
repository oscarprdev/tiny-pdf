// Package storage defines where the files of the app live. Each provider
// (Postgres, local disk) implements Storage, and the server receives one
// through its constructor.
package storage

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned when a key does not exist.
var ErrNotFound = errors.New("storage: not found")

// Object describes a stored file.
type Object struct {
	Key     string
	Size    int64
	Updated time.Time
}

// Storage is the common interface every storage provider implements.
type Storage interface {
	List(ctx context.Context, prefix string) ([]Object, error) // keys starting with prefix
	Get(ctx context.Context, key string) ([]byte, error)
	Put(ctx context.Context, key string, data []byte) error
	Delete(ctx context.Context, key string) error
	Name() string
}
