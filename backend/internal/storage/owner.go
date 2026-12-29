package storage

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
)

// ErrNoOwner is returned when nothing says whose files a request is about.
var ErrNoOwner = errors.New("storage: no owner")

type ownerKey struct{}

// WithOwner says whose files the calls made with the context are about. The
// empty id is the single user of an app without sign-in.
func WithOwner(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, ownerKey{}, userID)
}

// Owner is the user set by WithOwner.
func Owner(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(ownerKey{}).(string)
	return id, ok
}

// PerOwner gives every user a namespace of their own inside inner, taken from
// the context of each call: users/<hex of the id>/<key>. Without an owner in
// the context every call fails. The empty owner is the root of inner, where an
// app without sign-in has always kept its files.
func PerOwner(inner Storage) Storage { return perOwner{inner} }

type perOwner struct{ inner Storage }

func (p perOwner) prefix(ctx context.Context) (string, error) {
	id, ok := Owner(ctx)
	switch {
	case !ok:
		return "", ErrNoOwner
	case id == "":
		return "", nil
	}
	// Hex keeps any id a single, safe path segment, and no two ids share one.
	return "users/" + hex.EncodeToString([]byte(id)) + "/", nil
}

func (p perOwner) Name() string { return p.inner.Name() }

func (p perOwner) List(ctx context.Context, prefix string) ([]Object, error) {
	root, err := p.prefix(ctx)
	if err != nil {
		return nil, err
	}
	objs, err := p.inner.List(ctx, root+prefix)
	if err != nil {
		return nil, err
	}
	for i := range objs {
		objs[i].Key = strings.TrimPrefix(objs[i].Key, root)
	}
	return objs, nil
}

func (p perOwner) Get(ctx context.Context, key string) ([]byte, error) {
	root, err := p.prefix(ctx)
	if err != nil {
		return nil, err
	}
	return p.inner.Get(ctx, root+key)
}

func (p perOwner) Put(ctx context.Context, key string, data []byte) error {
	root, err := p.prefix(ctx)
	if err != nil {
		return err
	}
	return p.inner.Put(ctx, root+key, data)
}

func (p perOwner) Delete(ctx context.Context, key string) error {
	root, err := p.prefix(ctx)
	if err != nil {
		return err
	}
	return p.inner.Delete(ctx, root+key)
}
