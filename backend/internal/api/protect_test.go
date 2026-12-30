package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"tinypdf/internal/native"
	"tinypdf/internal/native/nativetest"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// protectedSample passes for an encrypted PDF: its trailer says it is one.
func protectedSample() []byte {
	return bytes.Replace(pdf.Sample(false), []byte("/Root 1 0 R"), []byte("/Root 1 0 R /Encrypt << >>"), 1)
}

// protectingQPDF keeps the jobs it is given and leaves out behind, unless it is nil.
type protectingQPDF struct {
	mu   sync.Mutex
	out  []byte
	jobs []native.Job
}

func (*protectingQPDF) Available(native.Tool) error { return nil }

func (f *protectingQPDF) Run(_ context.Context, _ native.Tool, job native.Job) (native.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobs = append(f.jobs, job)
	res := native.Result{Files: map[string][]byte{}}
	if f.out != nil {
		res.Files["a.pdf"] = f.out
	}
	return res, nil
}

// protectLog takes what is logged, also while a request is still ending.
type protectLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *protectLog) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *protectLog) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestProtectHandsQPDFThePasswordsInASecretFile(t *testing.T) {
	fake := &protectingQPDF{out: protectedSample()}
	s := New(testStore(t), "", signIn(t))
	s.WithTools(fake, s.pdfWorker, s.guestTools)
	c := as(t, s, "mia-protect")
	id := uploaded(t, c)
	long := strings.Repeat("é", 63) + "x" // 127 bytes

	for _, tt := range []struct {
		name    string
		options protectOptions
		want    []string // the lines between --encrypt and --
	}{
		{"a password to open", protectOptions{OpenPassword: "sesame"},
			[]string{"--user-password=sesame", "--owner-password=sesame", "--bits=256"}},
		{"no printing", protectOptions{OwnerPassword: "boss", BlockPrinting: true},
			[]string{"--user-password=", "--owner-password=boss", "--bits=256", "--print=none"}},
		{"no changes", protectOptions{OwnerPassword: "boss", BlockChanges: true},
			[]string{"--user-password=", "--owner-password=boss", "--bits=256", "--modify=none"}},
		{"everything", protectOptions{OpenPassword: "sesame", OwnerPassword: "boss", BlockPrinting: true, BlockChanges: true},
			[]string{"--user-password=sesame", "--owner-password=boss", "--bits=256", "--print=none", "--modify=none"}},
		{"127 bytes", protectOptions{OpenPassword: long},
			[]string{"--user-password=" + long, "--owner-password=" + long, "--bits=256"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := client{t, c.url}
			fake.jobs = nil
			out := c.tool(id, "protect", tt.options, http.StatusCreated)
			if len(out.Files) != 1 || out.Files[0].Name != "a-protected.pdf" {
				t.Fatalf("files = %+v", out.Files)
			}
			if len(fake.jobs) != 1 {
				t.Fatalf("%d runs", len(fake.jobs))
			}
			job := fake.jobs[0]
			if want := []string{"--warning-exit-0", "@secret/args", "in/a.pdf", "out/a.pdf"}; !slices.Equal(job.Args, want) {
				t.Errorf("args = %q", job.Args)
			}
			if len(job.Files) != 1 || !bytes.Equal(job.Files["a.pdf"], pdf.Sample(false)) {
				t.Error("qpdf was not given the PDF alone")
			}
			want := "--encrypt\n" + strings.Join(tt.want, "\n") + "\n--\n"
			if len(job.Secrets) != 1 || string(job.Secrets["args"]) != want || job.Stdin != nil {
				t.Errorf("secret = %q, want %q", job.Secrets["args"], want)
			}
		})
	}
}

func TestProtectRefusesBeforeRunningAnything(t *testing.T) {
	fake := &protectingQPDF{out: protectedSample()}
	s := New(testStore(t), "", signIn(t))
	s.WithTools(fake, s.pdfWorker, s.guestTools)
	c := as(t, s, "noa-protect")
	id := uploaded(t, c)

	for _, tt := range []struct {
		name    string
		options protectOptions
		want    string
	}{
		{"nothing asked for", protectOptions{}, "Set a password to open"},
		{"only an owner password", protectOptions{OwnerPassword: "hunter2"}, "Set a password to open"},
		{"blocking without an owner password", protectOptions{OpenPassword: "hunter2", BlockPrinting: true}, "needs an owner password"},
		{"changes blocked without one", protectOptions{BlockChanges: true}, "needs an owner password"},
		{"the same password twice", protectOptions{OpenPassword: "hunter2", OwnerPassword: "hunter2", BlockChanges: true}, "has to be different"},
		{"a line break", protectOptions{OpenPassword: "hunter2\n--decrypt"}, "control characters"},
		{"a carriage return", protectOptions{OwnerPassword: "hunter2\r", BlockPrinting: true}, "control characters"},
		{"a tab", protectOptions{OpenPassword: "hunter2\t"}, "control characters"},
		{"a null", protectOptions{OpenPassword: "hunter2\x00"}, "control characters"},
		{"not text", protectOptions{OpenPassword: "hunter2\uFFFD"}, "control characters"},
		{"128 bytes", protectOptions{OpenPassword: "hunter2" + strings.Repeat("a", 121)}, "up to 127 bytes"},
		{"64 letters of 2 bytes", protectOptions{OwnerPassword: strings.Repeat("é", 64), BlockPrinting: true}, "up to 127 bytes"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := string(client{t, c.url}.call("POST", "/api/pdfs/"+id+"/tools/protect", tt.options, http.StatusUnprocessableEntity))
			if !strings.Contains(body, tt.want) {
				t.Errorf("answer = %s", body)
			}
			for _, password := range []string{"hunter2", "éé"} {
				if strings.Contains(body, password) {
					t.Errorf("quotes the password: %s", body)
				}
			}
		})
	}
	if len(fake.jobs) != 0 {
		t.Errorf("qpdf ran %d times", len(fake.jobs))
	}
	var list []File
	json.Unmarshal(c.call("GET", "/api/pdfs", nil, http.StatusOK), &list)
	if len(list) != 1 {
		t.Errorf("files = %+v", list)
	}
}

func TestProtectKeepsOnlyWhatIsEncrypted(t *testing.T) {
	fake := &protectingQPDF{}
	s := New(testStore(t), "", signIn(t))
	s.WithTools(fake, s.pdfWorker, s.guestTools)
	c := as(t, s, "ola-protect")
	id := uploaded(t, c)
	options := protectOptions{OpenPassword: "hunter2"}

	for name, out := range map[string][]byte{"nothing written": nil, "not encrypted": pdf.Sample(false), "not a PDF": []byte("junk")} {
		fake.out = out
		if body := c.call("POST", "/api/pdfs/"+id+"/tools/protect", options, http.StatusUnprocessableEntity); !strings.Contains(string(body), "couldn’t be processed") {
			t.Errorf("%s: %s", name, body)
		}
	}
	var list []File
	json.Unmarshal(c.call("GET", "/api/pdfs", nil, http.StatusOK), &list)
	if len(list) != 1 {
		t.Fatalf("files = %+v", list)
	}

	// A protected PDF can't be protected again.
	fake.out = protectedSample()
	made := c.tool(id, "protect", options, http.StatusCreated).Files[0]
	runs := len(fake.jobs)
	if body := c.call("POST", "/api/pdfs/"+made.ID+"/tools/protect", options, http.StatusUnprocessableEntity); !strings.Contains(string(body), pdf.ErrEncrypted.Error()) {
		t.Errorf("answer = %s", body)
	}
	if len(fake.jobs) != runs {
		t.Error("qpdf ran on a protected PDF")
	}
}

func TestProtectKeepsNoPassword(t *testing.T) {
	logged := &protectLog{}
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	dir := t.TempDir()
	store, err := storage.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(store, "", signIn(t))
	s.WithTools(&protectingQPDF{out: protectedSample()}, s.pdfWorker, s.guestTools)
	c := as(t, s, "pia-protect")
	id := uploaded(t, c)
	before := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK)

	options := protectOptions{OpenPassword: "open-hunter2", OwnerPassword: "owner-hunter2", BlockPrinting: true}
	made := c.tool(id, "protect", options, http.StatusCreated).Files[0]
	if got := kinds(c.history(made.ID)); got != "upload" {
		t.Errorf("history = %s", got)
	}
	if after := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK); !bytes.Equal(before, after) || kinds(c.history(id)) != "upload" {
		t.Error("the original changed")
	}

	stored := 0
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		stored++
		data, err := os.ReadFile(path)
		if bytes.Contains(data, []byte("hunter2")) || strings.Contains(path, "hunter2") {
			t.Errorf("a password is stored in %s", path)
		}
		return err
	})
	if err != nil || stored < 4 { // both PDFs and their first versions
		t.Errorf("looked at %d files: %v", stored, err)
	}
	if got := logged.String(); !strings.Contains(got, "/tools/protect") || strings.Contains(got, "hunter2") {
		t.Errorf("log = %s", got)
	}
}

func TestProtectNeedsQPDF(t *testing.T) {
	s := New(testStore(t), "", signIn(t))
	s.WithTools(runner{missing: true}, s.pdfWorker, s.guestTools)
	c := as(t, s, "quin-protect")
	id := uploaded(t, c)
	c.tool(id, "protect", protectOptions{OpenPassword: "sesame"}, http.StatusNotImplemented)

	var health struct {
		Tools map[string]struct{ Guests, Available bool }
	}
	json.Unmarshal(c.call("GET", "/api/health", nil, http.StatusOK), &health)
	if got, ok := health.Tools["protect"]; !ok || !got.Guests || got.Available {
		t.Errorf("health = %+v, %t", got, ok)
	}
}

// The real qpdf, through the whole chain, signed in and as a guest.
func TestProtectWithQPDF(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.QPDF{})
	s := New(testStore(t), "", signIn(t)).
		WithTools(sandbox, NewToolSubprocess(os.Args[0], PDFWorkerArg), NewGuestToolSubprocess(os.Args[0], GuestWorkerArg)).
		WithPDFWorker(NewPDFSubprocess(os.Args[0], PDFWorkerArg)).
		WithGuestRunner(NewSubprocess(os.Args[0], GuestWorkerArg))
	c := as(t, s, "rui-protect")
	id := uploaded(t, c)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)

	signedIn := func(t *testing.T, options protectOptions) []byte {
		c := client{t, c.url}
		made := c.tool(id, "protect", options, http.StatusCreated).Files[0]
		return c.call("GET", "/api/pdfs/"+made.ID, nil, http.StatusOK)
	}
	guest := func(t *testing.T, options protectOptions) []byte {
		body, _ := json.Marshal(options)
		// The tool has to be named, which asGuest has no place for: it goes in
		// the query, and what asGuest adds ends up in a parameter nobody reads.
		out := asGuest(t, srv.URL+"/api/guest?tool=protect&unused=", "POST", "/api/pdfs/1-a.pdf/tools/protect", body,
			map[string][]byte{"1-a.pdf": pdf.Sample(false)}, http.StatusOK)
		for _, data := range out.files {
			return data
		}
		t.Fatalf("no file: %s", out.result)
		return nil
	}

	// qpdf runs it on locked, with the password if there is one.
	qpdf := func(t *testing.T, locked []byte, password string, args ...string) (native.Result, error) {
		job := native.Job{Args: args, Files: map[string][]byte{"a.pdf": locked}}
		if password != "" {
			job.Args = append([]string{"@secret/args"}, args...)
			job.Secrets = map[string][]byte{"args": []byte("--password=" + password + "\n")}
		}
		return sandbox.Run(t.Context(), native.QPDF{}, job)
	}
	opens := func(t *testing.T, locked []byte, password string) {
		t.Helper()
		res, err := qpdf(t, locked, password, "--decrypt", "in/a.pdf", "out/a.pdf")
		if err != nil {
			t.Fatalf("with %q: %v\nstdout: %s\nstderr: %s", password, err, res.Stdout, res.Stderr)
		}
		if _, err := pdf.Open(res.Files["a.pdf"]); err != nil {
			t.Fatalf("unlocked with %q: %v\nstderr: %s", password, err, res.Stderr)
		}
	}
	staysShut := func(t *testing.T, locked []byte, password string) {
		t.Helper()
		res, err := qpdf(t, locked, password, "--decrypt", "in/a.pdf", "out/a.pdf")
		if err == nil {
			t.Errorf("opens with %q\nstdout: %s\nstderr: %s", password, res.Stdout, res.Stderr)
		}
	}

	for through, protected := range map[string]func(*testing.T, protectOptions) []byte{"signed in": signedIn, "guest": guest} {
		t.Run(through, func(t *testing.T) {
			for name, password := range map[string]string{
				"spaces at both ends": "  open sesame  ",
				"quotes":              `say "friend" and 'enter'`,
				"backslashes":         `a\b\\c\n`,
				"leading dashes":      "--decrypt",
				"leading at":          "@secret/args",
				"not ASCII":           "contraseña €",
				"127 bytes":           strings.Repeat("é", 63) + "x",
			} {
				t.Run(name, func(t *testing.T) {
					locked := protected(t, protectOptions{OpenPassword: password})
					opens(t, locked, password)
					staysShut(t, locked, "wrong")
					staysShut(t, locked, "")
				})
			}

			for name, tt := range map[string]struct {
				options       protectOptions
				print, modify string
			}{
				"only a password":                   {protectOptions{OpenPassword: "sesame"}, "allowed", "allowed"},
				"no printing":                       {protectOptions{OpenPassword: "sesame", OwnerPassword: "boss", BlockPrinting: true}, "not allowed", "allowed"},
				"no changes":                        {protectOptions{OpenPassword: "sesame", OwnerPassword: "boss", BlockChanges: true}, "allowed", "not allowed"},
				"neither, opens without a password": {protectOptions{OwnerPassword: "boss", BlockPrinting: true, BlockChanges: true}, "not allowed", "not allowed"},
			} {
				t.Run(name, func(t *testing.T) {
					locked := protected(t, tt.options)
					opens(t, locked, tt.options.OpenPassword)
					res, err := qpdf(t, locked, tt.options.OpenPassword, "--show-encryption", "in/a.pdf")
					out := string(res.Stdout)
					if err != nil {
						t.Fatalf("%v\nstdout: %s\nstderr: %s", err, out, res.Stderr)
					}
					for _, want := range []string{
						`R = 6`, `AESv3`,
						`print low resolution: ` + tt.print,
						`modify anything: ` + tt.modify,
					} {
						if !regexp.MustCompile(`(?im)` + want + `\s*$`).MatchString(out) {
							t.Errorf("no %q in:\n%s\nstderr: %s", want, out, res.Stderr)
						}
					}
				})
			}
		})
	}
}
