package storage

import (
	"context"
	"fmt"
)

// QuotaError is returned when a write would take a user past what they may keep.
type QuotaError struct{ Limit int64 } // bytes

func (e *QuotaError) Error() string {
	return fmt.Sprintf("storage: over the limit of %d bytes", e.Limit)
}

// Budget is a Storage that can say beforehand whether more bytes fit, so a
// change made of several writes is refused before the first.
type Budget interface {
	Room(ctx context.Context, extra int64) error
}

type approvedKey struct{}

// Approved marks writes a limit must not refuse one by one: those of a change
// that Room already accepted as a whole, and copies of a file that is about to
// be deleted, so a user who is over the limit can still rename.
func Approved(ctx context.Context) context.Context {
	return context.WithValue(ctx, approvedKey{}, true)
}

// IsApproved tells whether ctx carries Approved.
func IsApproved(ctx context.Context) bool { return ctx.Value(approvedKey{}) != nil }

// Limited lets whatever List sees, which is one user's files around PerOwner,
// hold up to limit bytes. Only writes that add to it are refused, and nothing
// is removed: a user already over the limit can still read and delete.
func Limited(inner Storage, limit int64) Storage { return limited{inner, limit} }

type limited struct {
	Storage
	limit int64
}

// used is what is kept now, and what of it is under key.
func (l limited) used(ctx context.Context, key string) (total, atKey int64, err error) {
	objs, err := l.List(ctx, "")
	for _, o := range objs {
		total += o.Size
		if o.Key == key {
			atKey = o.Size
		}
	}
	return total, atKey, err
}

func (l limited) Room(ctx context.Context, extra int64) error {
	if extra <= 0 {
		return nil
	}
	total, _, err := l.used(ctx, "")
	if err == nil && total+extra > l.limit {
		return &QuotaError{l.limit}
	}
	return err
}

func (l limited) Put(ctx context.Context, key string, data []byte) error {
	if !IsApproved(ctx) {
		total, old, err := l.used(ctx, key)
		if err != nil {
			return err
		}
		if grown := int64(len(data)) - old; grown > 0 && total+grown > l.limit {
			return &QuotaError{l.limit}
		}
	}
	return l.Storage.Put(ctx, key, data)
}
