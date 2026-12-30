package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalRejectsEscapingKeys(t *testing.T) {
	local, _ := NewLocal(t.TempDir())
	for _, key := range []string{"../x.pdf", "a/../../x", "/abs", "a//b", `a\..\b`} {
		if err := local.Put(context.Background(), key, []byte("x")); err == nil {
			t.Errorf("key %q was accepted", key)
		}
	}
}

func TestStorages(t *testing.T) {
	local, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stores := []Storage{local}
	for _, s := range stores {
		t.Run(s.Name(), func(t *testing.T) {
			ctx := context.Background()
			if err := s.Put(ctx, "a.pdf", []byte("%PDF-1.4")); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(ctx, "a.pdf")
			if err != nil || string(got) != "%PDF-1.4" {
				t.Fatalf("get = %q, %v", got, err)
			}
			if err := s.Put(ctx, "history/a.pdf/1-edit.pdf", []byte("v1")); err != nil {
				t.Fatal(err)
			}
			list, err := s.List(ctx, "")
			if err != nil || len(list) != 2 || list[0].Key != "a.pdf" || list[0].Size != 8 || list[1].Key != "history/a.pdf/1-edit.pdf" {
				t.Fatalf("list = %+v, %v", list, err)
			}
			list, err = s.List(ctx, "history/a.pdf/")
			if err != nil || len(list) != 1 || list[0].Size != 2 {
				t.Fatalf("prefix list = %+v, %v", list, err)
			}
			if err := s.Delete(ctx, "history/a.pdf/1-edit.pdf"); err != nil {
				t.Fatal(err)
			}
			if err := s.Delete(ctx, "a.pdf"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Get(ctx, "a.pdf"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("expected not found, got %v", err)
			}
		})
	}
}

func TestTheLocalFolderIsPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o755); err != nil { // as an earlier version made it
		t.Fatal(err)
	}
	if _, err := NewLocal(dir); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}
}
