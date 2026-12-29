package storage

import (
	"context"
	"errors"
	"testing"
)

func TestPerOwnerKeepsUsersApartAndFailsClosed(t *testing.T) {
	local, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := PerOwner(local)

	nobody := context.Background()
	_, listErr := s.List(nobody, "")
	_, getErr := s.Get(nobody, "a.pdf")
	for name, err := range map[string]error{
		"list": listErr, "get": getErr,
		"put": s.Put(nobody, "a.pdf", []byte("x")), "delete": s.Delete(nobody, "a.pdf"),
	} {
		if !errors.Is(err, ErrNoOwner) {
			t.Errorf("%s without an owner = %v, want ErrNoOwner", name, err)
		}
	}

	single := WithOwner(nobody, "")
	// An id that looks like a path stays inside its own namespace.
	one, two := WithOwner(nobody, "one"), WithOwner(nobody, "../one")
	for ctx, data := range map[context.Context]string{single: "root", one: "1", two: "2"} {
		if err := s.Put(ctx, "a.pdf", []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	for ctx, want := range map[context.Context]string{single: "root", one: "1", two: "2"} {
		if got, err := s.Get(ctx, "a.pdf"); err != nil || string(got) != want {
			t.Errorf("get = %q, %v, want %q", got, err, want)
		}
	}
	if objs, err := s.List(one, ""); err != nil || len(objs) != 1 || objs[0].Key != "a.pdf" {
		t.Errorf("list = %+v, %v", objs, err)
	}
	// The single user's files are where they have always been.
	if got, err := local.Get(nobody, "a.pdf"); err != nil || string(got) != "root" {
		t.Errorf("root = %q, %v", got, err)
	}
}
