// Command tiny-pdf runs the backend API.
//
// Storage is Cloudflare R2 when R2_ACCESS_KEY_ID, R2_SECRET_ACCESS_KEY,
// R2_BUCKET and R2_ACCOUNT_ID (or R2_ENDPOINT) are set, else a local folder.
package main

import (
	"bufio"
	"log"
	"net/http"
	"os"
	"strings"

	"tinypdf/internal/api"
	"tinypdf/internal/storage"
)

func main() {
	loadEnv("../.env", ".env")

	store, err := newStorage()
	if err != nil {
		log.Fatal(err)
	}
	addr := ":" + env("PORT", "8080")
	log.Printf("tiny-pdf backend listening on %s (storage %s)", addr, store.Name())
	log.Fatal(http.ListenAndServe(addr, api.New(store, os.Getenv("STATIC_DIR"))))
}

// newStorage picks the storage strategy from the environment.
func newStorage() (storage.Storage, error) {
	cfg := storage.R2Config{
		AccountID:       os.Getenv("R2_ACCOUNT_ID"),
		AccessKeyID:     os.Getenv("R2_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("R2_SECRET_ACCESS_KEY"),
		Bucket:          os.Getenv("R2_BUCKET"),
		Endpoint:        os.Getenv("R2_ENDPOINT"),
	}
	if cfg.AccessKeyID != "" && cfg.SecretAccessKey != "" && cfg.Bucket != "" && (cfg.AccountID != "" || cfg.Endpoint != "") {
		return storage.NewR2(cfg, nil), nil
	}
	log.Print("R2 is not configured, storing PDFs on disk (see .env.example)")
	return storage.NewLocal(env("DATA_DIR", "data"))
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// loadEnv reads KEY=VALUE lines without overriding the real environment.
func loadEnv(paths ...string) {
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			k, v, ok := strings.Cut(line, "=")
			if !ok || strings.HasPrefix(line, "#") {
				continue
			}
			k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
			if _, set := os.LookupEnv(k); !set {
				os.Setenv(k, v)
			}
		}
		f.Close()
	}
}
