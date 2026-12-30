// Command tiny-pdf runs the backend API.
//
// Files are kept in Postgres when DATABASE_URL is set, else in a local folder
// (DATA_DIR). Either way every signed-in user only reaches their own.
//
// Sign-in goes through Auth Manager when AUTH_URL is set (AUTH_APP_ID is
// this app's slug there, tiny-pdf by default); without it anyone can use
// the API, which is fine on a laptop.
//
// The server listens beyond this computer only when both AUTH_URL and
// DATABASE_URL are set, so a deployment that lost one of them can't be reached
// instead of running open or on a disk that is wiped. LISTEN_HOST overrides.
//
// With sign-in on, each user keeps up to USER_QUOTA_MB of files (500 by default).
//
// Admins (the "admin" role in Auth Manager) can also save a copy of a file to
// the root of the my-r2-bucket service set by BUCKET_URL and BUCKET_API_KEY.
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	"tinypdf/internal/api"
	"tinypdf/internal/auth"
	"tinypdf/internal/native"
	"tinypdf/internal/save"
	"tinypdf/internal/storage"
)

func main() {
	// A step of running a tool, which gets no settings either.
	if code, done := native.Dispatch(os.Args); done {
		os.Exit(code)
	}
	native.Harden()
	// Started by the server itself to work on one request with a PDF in it. This
	// comes before anything reads settings: a worker gets none.
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case api.GuestWorkerArg:
			os.Exit(api.GuestWorker(os.Stdin, os.Stdout))
		case api.PDFWorkerArg:
			os.Exit(api.RunPDFWorker(os.Stdin, os.Stdout))
		}
	}

	loadEnv("../.env", ".env")
	executable, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}

	verifier := newAuth()
	database := os.Getenv("DATABASE_URL")
	store, err := newStorage(database)
	if err != nil {
		log.Fatal(err)
	}
	production := verifier.Config() != nil && database != ""
	addr := listenAddr(os.Getenv("LISTEN_HOST"), env("PORT", "8080"), production)
	if !production {
		log.Print("local development mode (AUTH_URL and DATABASE_URL are not both set): only this computer can connect unless LISTEN_HOST says otherwise")
	}
	handler := api.New(store, os.Getenv("STATIC_DIR"), verifier).WithSaver(newSaver()).
		WithClientIPHeader(clientIPHeader(os.Getenv("CLIENT_IP_HEADER"), os.Getenv("RAILWAY_ENVIRONMENT_NAME"))).
		WithGuestRunner(api.NewSubprocess(executable, api.GuestWorkerArg)).
		WithPDFWorker(api.NewPDFSubprocess(executable, api.PDFWorkerArg)).
		WithTools(newTools(), api.NewToolSubprocess(executable, api.PDFWorkerArg), api.NewGuestToolSubprocess(executable, api.GuestWorkerArg))
	quota, err := userQuota(os.Getenv("USER_QUOTA_MB"))
	if err != nil {
		log.Fatal(err)
	}
	// Without sign-in there is one user, the owner of this computer: no limit.
	if verifier.Config() != nil {
		handler.WithQuota(quota)
	}
	server := newServer(addr, handler)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("tiny-pdf backend listening on %s (storage %s)", addr, store.Name())
	log.Fatal(server.Serve(limitListener(listener, api.MaxConnections)))
}

// userQuota is the bytes each user may keep, from USER_QUOTA_MB.
func userQuota(mb string) (int64, error) {
	if mb == "" {
		return api.DefaultUserQuota, nil
	}
	n, err := strconv.ParseInt(mb, 10, 64)
	if err != nil || n <= 0 || n > 1<<30 {
		return 0, fmt.Errorf("USER_QUOTA_MB must be a whole number of megabytes above zero, not %q", mb)
	}
	return n << 20, nil
}

// listenAddr is where the server listens. LISTEN_HOST wins; without it, only a
// production setup (sign-in and a database) is reachable from other computers.
func listenAddr(host, port string, production bool) string {
	if host == "" && !production {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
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

// newTools picks what runs the programs of the tools: a sandbox, or nothing
// where one can't be made.
func newTools() native.Runner {
	sandbox := native.NewSandbox()
	if err := sandbox.Check(); err != nil {
		log.Printf("the tools that need a program are off: %v", err)
		return native.Off{}
	}
	return sandbox
}

// newSaver picks where Save puts a copy: the root of the my-r2-bucket
// service when it is configured, else nowhere.
func newSaver() save.Target {
	if u, key := os.Getenv("BUCKET_URL"), os.Getenv("BUCKET_API_KEY"); u != "" && key != "" {
		return save.NewBucket(u, key, nil)
	}
	return save.Off{}
}

// newStorage picks the storage strategy: Postgres when there is a database,
// else a local folder. A bucket is never where files are kept.
func newStorage(databaseURL string) (storage.Storage, error) {
	if databaseURL == "" {
		log.Print("DATABASE_URL is not set, storing files on disk (see README.md)")
		return storage.NewLocal(env("DATA_DIR", "data"))
	}
	return storage.OpenPostgres(context.Background(), databaseURL)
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

// clientIPHeader is the header that carries the caller's address: the one named
// by CLIENT_IP_HEADER, else Railway's on Railway. Elsewhere none is believed.
func clientIPHeader(explicit, railway string) string {
	if explicit == "" && railway != "" {
		return "X-Real-IP" // Railway's proxy says who is calling
	}
	return explicit
}

// newServer is the HTTP server with its timeouts. A body or a reply also has
// to keep moving, see api's pace.go.
func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: api.ReadHeaderTimeout,
		ReadTimeout:       api.ReadTimeout,
		WriteTimeout:      api.WriteTimeout,
		IdleTimeout:       api.IdleTimeout,
	}
}

// limitListener accepts at most n connections at a time; the rest wait.
func limitListener(l net.Listener, n int) net.Listener {
	return &limited{Listener: l, slots: make(chan struct{}, n), closed: make(chan struct{})}
}

type limited struct {
	net.Listener
	slots  chan struct{} // one token per open connection
	closed chan struct{}
	once   sync.Once
}

func (l *limited) Accept() (net.Conn, error) {
	select {
	case l.slots <- struct{}{}:
	case <-l.closed:
		return nil, net.ErrClosed
	}
	conn, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}
	return &limitedConn{Conn: conn, release: sync.OnceFunc(func() { <-l.slots })}, nil
}

func (l *limited) Close() error {
	l.once.Do(func() { close(l.closed) })
	return l.Listener.Close()
}

type limitedConn struct {
	net.Conn
	release func()
}

func (c *limitedConn) Close() error {
	defer c.release()
	return c.Conn.Close()
}
