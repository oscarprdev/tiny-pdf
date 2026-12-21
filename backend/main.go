// Command tiny-pdf runs the backend API.
//
// Storage is, in this order: a my-r2-bucket service when BUCKET_URL and
// BUCKET_API_KEY are set; Cloudflare R2 when R2_ACCESS_KEY_ID,
// R2_SECRET_ACCESS_KEY, R2_BUCKET and R2_ACCOUNT_ID (or R2_ENDPOINT) are
// set; else a local folder.
//
// Sign-in goes through Auth Manager when AUTH_URL is set (AUTH_APP_ID is
// this app's slug there, tiny-pdf by default); without it anyone can use
// the API, which is fine on a laptop. DEMO_EMAIL and DEMO_PASSWORD add a
// shared demo account the sign-in page offers in a toast.
//
// Save puts a copy of a file at the root of the my-r2-bucket service when
// BUCKET_URL and BUCKET_API_KEY are set, whatever the storage is.
package main

import (
	"bufio"
	"log"
	"net/http"
	"os"
	"strings"

	"tinypdf/internal/api"
	"tinypdf/internal/auth"
	"tinypdf/internal/save"
	"tinypdf/internal/storage"
)

func main() {
	loadEnv("../.env", ".env")

	store, err := newStorage()
	if err != nil {
		log.Fatal(err)
	}
	verifier := newAuth()
	addr := ":" + env("PORT", "8080")
	log.Printf("tiny-pdf backend listening on %s (storage %s)", addr, store.Name())
	log.Fatal(http.ListenAndServe(addr, api.New(store, os.Getenv("STATIC_DIR"), verifier).WithDemo(newDemo(verifier)).WithSaver(newSaver())))
}

// newDemo enables the shared demo account when DEMO_EMAIL and DEMO_PASSWORD
// are set and sign-in goes through Auth Manager.
func newDemo(v auth.Verifier) auth.Demo {
	manager, ok := v.(*auth.Manager)
	email, password := strings.TrimSpace(os.Getenv("DEMO_EMAIL")), os.Getenv("DEMO_PASSWORD")
	if !ok || email == "" || password == "" {
		return auth.NoDemo{}
	}
	log.Printf("demo account enabled (%s)", email)
	return auth.NewDemoAccount(manager, email, password)
}

// newAuth picks the sign-in strategy: Auth Manager when AUTH_URL is set, else open.
func newAuth() auth.Verifier {
	url := os.Getenv("AUTH_URL")
	if url == "" {
		log.Print("AUTH_URL is not set, anyone can use the API (see .env.example)")
		return auth.Open{}
	}
	appID := env("AUTH_APP_ID", "tiny-pdf")
	log.Printf("sign-in through %s as %s", url, appID)
	return auth.NewManager(url, appID, nil)
}

// newSaver picks where Save puts a copy: the root of the my-r2-bucket
// service when it is configured, else nowhere.
func newSaver() save.Target {
	if u, key := os.Getenv("BUCKET_URL"), os.Getenv("BUCKET_API_KEY"); u != "" && key != "" {
		return save.NewBucket(u, key, nil)
	}
	return save.Off{}
}

// newStorage picks the storage strategy from the environment.
func newStorage() (storage.Storage, error) {
	if u, key := os.Getenv("BUCKET_URL"), os.Getenv("BUCKET_API_KEY"); u != "" && key != "" {
		return storage.NewBucket(storage.BucketConfig{URL: u, APIKey: key, Folder: env("BUCKET_FOLDER", "tiny-pdf")}, nil), nil
	}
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
