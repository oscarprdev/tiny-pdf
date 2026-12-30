package storage

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Local stores files in a folder on disk. Used when there is no database.
// Keys may contain "/", which become subfolders.
type Local struct {
	dir string
}

// NewLocal creates the folder if needed. Only the user of the server may look
// into it.
func NewLocal(dir string) (*Local, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	os.Chmod(dir, 0o700) // one from before; the server can also use a folder it doesn't own
	return &Local{dir: dir}, nil
}

func (l *Local) Name() string { return "local:" + l.dir }

// path maps a key to a file inside the folder, refusing keys that could
// point outside it.
func (l *Local) path(key string) (string, error) {
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." || part == ".." || strings.ContainsRune(part, '\\') {
			return "", fmt.Errorf("storage: invalid key %q", key)
		}
	}
	return filepath.Join(l.dir, filepath.FromSlash(key)), nil
}

func (l *Local) List(_ context.Context, prefix string) ([]Object, error) {
	out := []Object{}
	err := filepath.WalkDir(l.dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || filepath.Ext(p) == ".tmp" {
			return err
		}
		rel, err := filepath.Rel(l.dir, p)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(rel)
		if !strings.HasPrefix(key, prefix) {
			return nil
		}
		if info, err := e.Info(); err == nil {
			out = append(out, Object{Key: key, Size: info.Size(), Updated: info.ModTime()})
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, err
}

func (l *Local) Get(_ context.Context, key string) ([]byte, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return b, err
}

func (l *Local) Put(_ context.Context, key string, data []byte) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (l *Local) Delete(_ context.Context, key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	if err == nil && filepath.Dir(p) != filepath.Clean(l.dir) {
		os.Remove(filepath.Dir(p)) // drop the folder once it is empty
	}
	return err
}
