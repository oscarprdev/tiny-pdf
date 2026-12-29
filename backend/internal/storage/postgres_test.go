package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOpenPostgresErrorsNeverQuoteThePassword(t *testing.T) {
	for _, url := range []string{
		"postgres://app:hunter2@127.0.0.1:1/db?sslmode=disable", // nothing listens there
		"postgres://app:hunter2@[broken/db",
		"postgres://app:hunter2@host:port/db",
	} {
		_, err := OpenPostgres(context.Background(), url)
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("OpenPostgres(%q) = %v", url, err)
		}
	}
}

// Needs a throwaway database: TINYPDF_TEST_DATABASE_URL=postgres://...
func TestPostgres(t *testing.T) {
	url := os.Getenv("TINYPDF_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TINYPDF_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := OpenPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	root := fmt.Sprintf("test-%d/", time.Now().UnixNano())
	// Written out of order; "%" and "_" must not act as wildcards.
	keys := []string{`a_b`, `axb`, `a%b`, `a\b`, `B`}
	for _, k := range keys {
		if err := db.Put(ctx, root+k, []byte(k)); err != nil {
			t.Fatal(err)
		}
		defer db.Delete(ctx, root+k)
	}

	list := func(prefix string) string {
		objs, err := db.List(ctx, root+prefix)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, o := range objs {
			if o.Size != int64(len(o.Key)-len(root)) || time.Since(o.Updated) > time.Minute {
				t.Errorf("object = %+v", o)
			}
			got = append(got, strings.TrimPrefix(o.Key, root))
		}
		return strings.Join(got, " ")
	}
	for prefix, want := range map[string]string{
		"":   `B a%b a\b a_b axb`, // by bytes, as the other providers
		"a_": `a_b`,
		"a%": `a%b`,
		`a\`: `a\b`,
		"z":  "",
	} {
		if got := list(prefix); got != want {
			t.Errorf("list %q = %q, want %q", prefix, got, want)
		}
	}

	binary := []byte{0, 1, 2, 0xff, '\\', '\''}
	if err := db.Put(ctx, root+"B", binary); err != nil {
		t.Fatal(err)
	}
	if got, err := db.Get(ctx, root+"B"); err != nil || string(got) != string(binary) {
		t.Fatalf("after replacing: %v, %v", got, err)
	}
	if err := db.Put(ctx, root+"B", nil); err != nil {
		t.Fatalf("an empty file: %v", err)
	}
	if err := db.Delete(ctx, root+"B"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Get(ctx, root+"B"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get after delete = %v", err)
	}
	if err := db.Delete(ctx, root+"B"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete again = %v", err)
	}
}

// Several servers can start against an empty database at the same moment.
func TestPostgresServersCanStartTogether(t *testing.T) {
	url := os.Getenv("TINYPDF_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TINYPDF_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := OpenPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	for round := 0; round < 3; round++ {
		// A schema of its own, so the table is missing and nobody else's is touched.
		schema := fmt.Sprintf("start_%d", time.Now().UnixNano())
		if _, err := db.db.Exec("CREATE SCHEMA " + schema); err != nil {
			t.Fatal(err)
		}
		defer db.db.Exec("DROP SCHEMA " + schema + " CASCADE")
		var wg sync.WaitGroup
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				s, err := OpenPostgres(ctx, url+sep+"search_path="+schema)
				if err != nil {
					t.Error(err)
					return
				}
				s.Close()
			}()
		}
		wg.Wait()
	}
}
