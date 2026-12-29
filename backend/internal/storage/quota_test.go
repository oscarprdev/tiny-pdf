package storage

import (
	"context"
	"errors"
	"testing"
)

func TestLimitedRefusesOnlyGrowthPastTheLimit(t *testing.T) {
	ctx := context.Background()
	inner := NewMemory(1 << 10)
	if err := inner.Put(ctx, "old", make([]byte, 20)); err != nil {
		t.Fatal(err)
	}
	s := Limited(inner, 10) // already over

	for _, tt := range []struct {
		name string
		err  error
		full bool
	}{
		{"a new file", s.Put(ctx, "new", []byte("x")), true},
		{"a larger file", s.Put(ctx, "old", make([]byte, 21)), true},
		{"a smaller file", s.Put(ctx, "old", make([]byte, 15)), false},
		{"an approved write", s.Put(Approved(ctx), "copy", make([]byte, 15)), false},
		{"room for more", s.(Budget).Room(ctx, 1), true},
		{"room for nothing", s.(Budget).Room(ctx, -5), false},
		{"delete", s.Delete(ctx, "copy"), false},
	} {
		var full *QuotaError
		if got := errors.As(tt.err, &full); got != tt.full || (!tt.full && tt.err != nil) {
			t.Errorf("%s: %v, want refused %t", tt.name, tt.err, tt.full)
		}
	}
}
