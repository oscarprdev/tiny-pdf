package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"tinypdf/internal/native"
	"tinypdf/internal/native/nativetest"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// signatureAppended is data with an update that adds a signature over all of it,
// one that means nothing.
func signatureAppended(data []byte) []byte {
	const blank = "[                                        ]"
	var b bytes.Buffer
	b.Write(data)
	offsets := map[int]int{}
	for _, o := range []struct {
		n    int
		body string
	}{
		{1, "<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [90 0 R] >> >>"},
		{90, "<< /FT /Sig /T (new) /V 91 0 R >>"},
		{91, "<< /Type /Sig /ByteRange " + blank + " /Contents <48656c6c6f> >>"},
	} {
		offsets[o.n] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", o.n, o.body)
	}
	prev := bytes.LastIndex(data, []byte("startxref\n"))
	var before int
	fmt.Sscanf(string(data[prev+len("startxref\n"):]), "%d", &before)
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n1 1\n%010d 00000 n\r\n90 2\n%010d 00000 n\r\n%010d 00000 n\r\n", offsets[1], offsets[90], offsets[91])
	fmt.Fprintf(&b, "trailer\n<< /Size 92 /Root 1 0 R /Prev %d >>\nstartxref\n%d\n%%%%EOF\n", before, xref)
	out := b.Bytes()
	open := bytes.LastIndex(out, []byte("<48656c6c6f>"))
	ranges := fmt.Sprintf("[0 %d %d %d]", open, open+12, len(out)-open-12)
	return bytes.Replace(out, []byte(blank), []byte(ranges+strings.Repeat(" ", len(blank)-len(ranges))), 1)
}

// signer stands for certutil, pk12util and pdfsig. The zero value signs.
type signer struct {
	mu   sync.Mutex
	jobs []native.Job
	ran  []string

	fail    string // the step that goes wrong: "import", "rename" or "sign"
	err     error  // how; by default the program exits with 1
	stderr  string
	listing string // of the certificates in the file
	name    string // the only one rename finds, when set
	out     []byte // what pdfsig writes, instead of a signature on what it got
	status  string // of the new signature
	cert    string
}

func (*signer) Available(native.Tool) error { return nil }

func (f *signer) Run(_ context.Context, tool native.Tool, job native.Job) (native.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	step := map[string]string{"certutil": "new", "pk12util": "import", "pdfsig": "check"}[tool.Name()]
	switch {
	case slices.Contains(job.Args, "-L"):
		step = "list"
	case slices.Contains(job.Args, "--rename"):
		step = "rename"
	case slices.Contains(job.Args, "-add-signature"):
		step = "sign"
	}
	f.jobs, f.ran = append(f.jobs, job), append(f.ran, step)
	if step == f.fail {
		err := f.err
		if err == nil {
			err = &native.ExitError{Tool: tool.Name(), Code: 1}
		}
		return native.Result{Stderr: []byte(f.stderr), Files: map[string][]byte{"a.pdf": []byte("%PDF-half")}}, err
	}
	if step == "rename" && f.name != "" && job.Args[4] != f.name {
		return native.Result{}, &native.ExitError{Tool: tool.Name(), Code: 255}
	}
	db := map[string][]byte{"cert9.db": []byte("db"), "key4.db": []byte("keys")}
	switch step {
	case "list":
		listing := f.listing
		if listing == "" {
			listing = "me                    u,u,u\nThe CA                ,,   \n"
		}
		header := "\nCertificate Nickname                                         Trust Attributes\n                                                             SSL,S/MIME,JAR/XPI\n\n"
		return native.Result{Stdout: []byte(header + listing)}, nil
	case "sign":
		out := f.out
		if out == nil {
			out = signatureAppended(job.Files["a.pdf"])
		}
		return native.Result{Files: map[string][]byte{"a.pdf": out}}, nil
	case "check":
		doc, err := pdf.Open(job.Files["a.pdf"])
		if err != nil {
			return native.Result{}, err
		}
		status, cert := f.status, f.cert
		if status == "" {
			status, cert = valid, untrusted
		}
		var blocks []string
		for i, s := range doc.SignatureFields(maxSignatures).Fields {
			blocks = append(blocks, block(i+1, s.Ranges, s.Whole, status, cert))
		}
		return native.Result{Stdout: []byte(output(blocks...))}, nil
	}
	return native.Result{Files: db}, nil
}

func signServer(t *testing.T, runner native.Runner, token string) client {
	t.Helper()
	s := New(testStore(t), "", signIn(t))
	s.WithTools(runner, s.pdfWorker, s.guestTools)
	return as(t, s, token)
}

var myCertificate = signOptions{Certificate: []byte("p12 SECRET-KEY"), Password: "hunter2"}

func TestSignKeepsTheCertificateAndPasswordOutOfArguments(t *testing.T) {
	fake := &signer{}
	c := signServer(t, fake, "sia-sign")
	id := uploaded(t, c)

	raw := c.call("POST", "/api/pdfs/"+id+"/tools/sign", myCertificate, http.StatusCreated)
	if got := string(raw); !strings.Contains(got, `"name":"a-signed.pdf"`) || !strings.Contains(got, `"info":{"signer":"Ana","date":"2026-12-30T14:39:27Z"}`) {
		t.Errorf("answer = %s", got)
	}
	if want := []string{"new", "import", "list", "rename", "sign", "new", "check"}; !slices.Equal(fake.ran, want) {
		t.Fatalf("ran %v", fake.ran)
	}
	for i, job := range fake.jobs {
		args := strings.Join(job.Args, " ")
		if strings.Contains(args, "hunter2") || strings.Contains(args, "SECRET") || job.Stdin != nil {
			t.Errorf("%s: args %q", fake.ran[i], args)
		}
		for name, data := range job.Files {
			if bytes.Contains(data, []byte("hunter2")) || bytes.Contains(data, []byte("SECRET")) && (fake.ran[i] != "import" || name != "id.p12") {
				t.Errorf("%s: %s holds a secret", fake.ran[i], name)
			}
		}
		if fake.ran[i] != "import" && job.Secrets != nil {
			t.Errorf("%s is given a secret", fake.ran[i])
		}
	}
	imported := fake.jobs[1]
	if want := []string{"-i", "in/id.p12", "-d", "sql:out", "-w", "secret/password"}; !slices.Equal(imported.Args, want) {
		t.Errorf("pk12util %q", imported.Args)
	}
	if string(imported.Secrets["password"]) != "hunter2\n" || imported.Files["out/key4.db"] == nil {
		t.Errorf("pk12util was given %q", imported.Secrets)
	}
	if want := []string{"--rename", "-d", "sql:out", "-n", "me", "--new-n", "tinypdf-signer"}; !slices.Equal(fake.jobs[3].Args, want) {
		t.Errorf("rename %q", fake.jobs[3].Args)
	}
	if want := []string{"-nssdir", "sql:in", "-add-signature", "-nick", "tinypdf-signer", "-digest", "SHA256", "in/a.pdf", "out/a.pdf"}; !slices.Equal(fake.jobs[4].Args, want) {
		t.Errorf("pdfsig %q", fake.jobs[4].Args)
	}
}

func TestSignFindsTheCertificateWithTheKey(t *testing.T) {
	for name, tt := range map[string]struct {
		listing string
		rename  []string // nil when there is nothing to rename
		refusal string
	}{
		"a colon in its name": {listing: "a: b   u,u,u\n", rename: []string{"NSS Certificate DB:a: b"}},
		"already prefixed":    {listing: "NSS Certificate DB:a: b   u,u,u\n", rename: []string{"NSS Certificate DB:a: b"}},
		"a long one":          {listing: strings.Repeat("n", 90) + " u,u,u\n", rename: []string{strings.Repeat("n", 90)}},
		"a leading space":     {listing: " lead   u,u,u\n", rename: []string{" lead"}},
		"already called that": {listing: "tinypdf-signer   u,u,u\n"},
		"no key":              {listing: "The CA   CT,C,C\n", refusal: "no private key"},
		"nothing":             {listing: "\n", refusal: "no private key"},
		"two keys":            {listing: "me   u,u,u\nyou   u,u,u\n", refusal: "more than one key"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &signer{listing: tt.listing}
			c := signServer(t, fake, "sol-sign")
			id := uploaded(t, c)
			want := http.StatusCreated
			if tt.refusal != "" {
				want = http.StatusUnprocessableEntity
			}
			body := c.call("POST", "/api/pdfs/"+id+"/tools/sign", myCertificate, want)
			if !strings.Contains(string(body), tt.refusal) {
				t.Errorf("answer = %s", body)
			}
			i := slices.Index(fake.ran, "rename")
			switch {
			case tt.rename == nil && i >= 0:
				t.Errorf("renamed: %q", fake.jobs[i].Args)
			case tt.rename != nil && (i < 0 || fake.jobs[i].Args[4] != tt.rename[0]):
				t.Errorf("ran %v", fake.ran)
			}
		})
	}
}

// “certutil -L” pads a name with spaces, so those it ends in are lost in it.
func TestSignFindsANameThatEndsInSpaces(t *testing.T) {
	for name, tt := range map[string]struct {
		spaces, renames, status int
	}{
		"none": {0, 1, http.StatusCreated},
		"one":  {1, 2, http.StatusCreated},
		"two":  {2, 3, http.StatusCreated},
		"more": {3, 3, http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &signer{name: "me" + strings.Repeat(" ", tt.spaces)}
			c := signServer(t, fake, "sid-spaces")
			c.call("POST", "/api/pdfs/"+uploaded(t, c)+"/tools/sign", myCertificate, tt.status)
			renames := 0
			for _, step := range fake.ran {
				if step == "rename" {
					renames++
				}
			}
			if renames != tt.renames {
				t.Errorf("ran %v", fake.ran)
			}
		})
	}
}

func TestSignKeepsNothingUnlessTheSignatureHolds(t *testing.T) {
	const cannot = "This certificate can’t sign PDFs here."
	const unreadable = "This isn’t a certificate file that can be read here. It has to be a .p12 or .pfx file."
	sample := pdf.Sample(false)
	for name, tt := range map[string]struct {
		fake   *signer
		status int
		want   string
	}{
		"a wrong password":  {&signer{fail: "import", stderr: "pk12util: PKCS12 decode not verified: SEC_ERROR_BAD_PASSWORD: ..."}, 422, "The password doesn’t open this certificate."},
		"not a certificate": {&signer{fail: "import", stderr: "SEC_ERROR_BAD_DER hunter2"}, 422, unreadable},
		"a failed import":   {&signer{fail: "import", err: native.ErrFailed}, 422, unreadable},
		"too slow":          {&signer{fail: "import", err: native.ErrTimeout}, 422, "took too long"},
		"too much memory":   {&signer{fail: "import", err: native.ErrMemory}, 422, "too complex"},
		"gone":              {&signer{fail: "sign", err: native.ErrNotAvailable}, 501, "isn’t available"},
		"a name in the way": {&signer{fail: "rename"}, 422, "name of the certificate"},
		"pdfsig fails":      {&signer{fail: "sign"}, 422, cannot},
		"nothing written":   {&signer{out: []byte{}}, 422, cannot},
		"another file":      {&signer{out: signatureAppended(pdf.Sample(true))}, 422, cannot},
		"no signature":      {&signer{out: append(bytes.Clone(sample), "% signed, honest\n"...)}, 422, cannot},
		"half a file":       {&signer{out: append(bytes.Clone(sample), "9 0 obj\n<<"...)}, 422, cannot},
		"not all of it":     {&signer{out: append(signatureAppended(sample), "% more\n"...)}, 422, cannot},
		"invalid":           {&signer{status: "Signature is Invalid."}, 422, cannot},
		"not verified":      {&signer{status: "Signature has not yet been verified."}, 422, cannot},
		"expired":           {&signer{status: valid, cert: "Certificate has Expired"}, 422, "This certificate isn’t valid today"},
	} {
		t.Run(name, func(t *testing.T) {
			c := signServer(t, tt.fake, "sue-sign")
			id := uploaded(t, c)
			body := c.call("POST", "/api/pdfs/"+id+"/tools/sign", myCertificate, tt.status)
			if !strings.Contains(string(body), tt.want) || bytes.Contains(body, []byte("hunter2")) {
				t.Errorf("answer = %s", body)
			}
			if listed(c) != 1 {
				t.Error("a file was kept")
			}
		})
	}
}

func TestSignRefusesBeforeRunningAnything(t *testing.T) {
	store := testStore(t)
	fake := &signer{}
	s := New(store, "", signIn(t))
	s.WithTools(fake, s.pdfWorker, s.guestTools)
	c := as(t, s, "sam-refused")
	plain := uploaded(t, c)

	with := func(password string) signOptions {
		return signOptions{Certificate: myCertificate.Certificate, Password: password}
	}
	catalog := func(extra string, more ...string) []byte {
		return classic(append([]string{
			"<< /Type /Catalog /Pages 2 0 R " + extra + " >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R >>",
		}, more...)...)
	}
	store1 := func(id string, data []byte) string {
		if err := storage.PerOwner(store).Put(storage.WithOwner(t.Context(), "sam-refused"), id, data); err != nil {
			t.Fatal(err)
		}
		return id
	}
	certified := store1("1-certified.pdf", catalog("/Perms << /DocMDP 4 0 R >>",
		"<< /Type /Sig /Reference [<< /TransformMethod /DocMDP /TransformParams << /P 1 >> >>] >>"))
	names := store1("2-names.pdf", catalog("/AcroForm << /Fields [4 0 R] >>", `<< /FT /Tx /T (a\n  b) >>`))
	locked := store1("3-locked.pdf", protectedSample())
	long := store1("4-long.pdf", pagesFixture(maxSignPages+1))

	for name, tt := range map[string]struct {
		id      string
		options signOptions
		want    string
	}{
		"no certificate":    {plain, signOptions{Password: "hunter2"}, "Choose your certificate file."},
		"a huge one":        {plain, signOptions{Certificate: make([]byte, 256<<10+1)}, "up to 256 KB"},
		"a line break":      {plain, with("hunter2\n-K"), "control characters"},
		"a carriage return": {plain, with("hunter2\r"), "control characters"},
		"a null":            {plain, with("hunter2\x00"), "control characters"},
		"a tab":             {plain, with("hunter2\t"), "control characters"},
		"a long password":   {plain, with("hunter2" + strings.Repeat("a", 506)), "up to 512 bytes"},
		"certified":         {certified, myCertificate, "certified so that nothing can be added to it"},
		"names":             {names, myCertificate, "can’t be signed here"},
		"protected":         {locked, myCertificate, protectedRefusal},
		"too many pages":    {long, myCertificate, "pages, and this tool takes up to 2000"},
	} {
		t.Run(name, func(t *testing.T) {
			body := client{t, c.url}.call("POST", "/api/pdfs/"+tt.id+"/tools/sign", tt.options, http.StatusUnprocessableEntity)
			if !strings.Contains(string(body), tt.want) || bytes.Contains(body, []byte("hunter2")) {
				t.Errorf("answer = %s", body)
			}
		})
	}
	if len(fake.jobs) != 0 {
		t.Errorf("ran %v", fake.ran)
	}
	// A signed PDF is signed again without being asked twice. Its signature is on
	// the page, where the fake leaves it.
	already := uploadPDF(t, c, classic(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Annots [4 0 R] >>",
		"<< /Type /Annot /Subtype /Widget /FT /Sig /T (s) /V << /Type /Sig /ByteRange [0 10 20 30] /Contents <00> >> >>",
	))
	c.tool(already, "sign", myCertificate, http.StatusCreated)
}

func TestSignNeedsItsPrograms(t *testing.T) {
	c := signServer(t, runner{missing: true}, "sky-sign")
	c.tool(uploaded(t, c), "sign", myCertificate, http.StatusNotImplemented)
}

// With the real programs: run where they are installed, as in CI.
func TestSignWithPDFSig(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.Certutil{}, native.PK12Util{}, native.PDFSig{})
	logged := &protectLog{}
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	dir := t.TempDir()
	store, err := storage.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(store, "", signIn(t)).
		WithTools(sandbox, NewToolSubprocess(os.Args[0], PDFWorkerArg), NewGuestToolSubprocess(os.Args[0], GuestWorkerArg)).
		WithPDFWorker(NewPDFSubprocess(os.Args[0], PDFWorkerArg)).
		WithGuestRunner(NewSubprocess(os.Args[0], GuestWorkerArg))
	c := as(t, s, "seb-sign")
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	me := identity(t, sandbox, "CN=Ana Signer,O=Acme")
	options := signOptions{Certificate: me.p12, Password: p12Password}

	id := uploaded(t, c)
	before := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK)
	sign := func(t *testing.T, id string, options signOptions) (string, []byte) {
		t.Helper()
		c := client{t, c.url}
		out := c.tool(id, "sign", options, http.StatusCreated)
		if len(out.Files) != 1 || !strings.Contains(fmt.Sprint(out.Info), "signer:Ana Signer") {
			t.Fatalf("answer = %+v", out)
		}
		return out.Files[0].ID, c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, http.StatusOK)
	}
	states := func(t *testing.T, id string) []string {
		t.Helper()
		var out []string
		for _, r := range askCheck(t, client{t, c.url}, id).Info.Signatures {
			changed := r.ChangedAfter != nil && *r.ChangedAfter
			out = append(out, fmt.Sprintf("%s %t", r.Integrity, changed))
		}
		return out
	}
	check := func(t *testing.T, id string, want ...string) {
		t.Helper()
		if got := states(t, id); !slices.Equal(got, want) {
			t.Errorf("signatures = %q, want %q", got, want)
		}
	}

	signedID, signed := sign(t, id, options)
	if !bytes.HasPrefix(signed, before) {
		t.Error("the signature is not an update of the original")
	}
	if after := c.call("GET", "/api/pdfs/"+id, nil, http.StatusOK); !bytes.Equal(before, after) || kinds(c.history(id)) != "upload" {
		t.Error("the original changed")
	}
	check(t, signedID, "intact false")

	t.Run("a byte changed", func(t *testing.T) {
		changed := bytes.Replace(signed, []byte("Tiny PDF sample form"), []byte("Tiny PDF sample farm"), 1)
		check(t, uploadPDF(t, client{t, c.url}, changed), "altered false")
	})
	t.Run("twice", func(t *testing.T) {
		twice, _ := sign(t, signedID, options)
		check(t, twice, "intact true", "intact false")
	})
	t.Run("edited after", func(t *testing.T) {
		c := client{t, c.url}
		out := c.call("POST", "/api/pdfs/"+signedID+"/tools/sign-draw?signed=break", drawn(inkPNG(200, 80, false)), http.StatusCreated)
		var made toolAnswer
		json.Unmarshal(out, &made)
		check(t, made.Files[0].ID, "intact true")
	})
	t.Run("odd names and passwords", func(t *testing.T) {
		for name, password := range map[string]string{"Ana: -x": "", "--empty-password": " contraseña € ", " lead": "a b", "trail ": "c"} {
			other := identityNamed(t, sandbox, name, password, "CN=Ana Signer", "-v", "12", "-k", "rsa", "-g", "2048")
			made, _ := sign(t, id, signOptions{Certificate: other.p12, Password: password})
			check(t, made, "intact false")
		}
	})
	refused := func(t *testing.T, options signOptions, want string) {
		t.Helper()
		c := client{t, c.url}
		count := listed(c)
		body := c.call("POST", "/api/pdfs/"+id+"/tools/sign", options, http.StatusUnprocessableEntity)
		if !strings.Contains(string(body), want) || bytes.Contains(body, []byte("hunter2")) {
			t.Errorf("answer = %s", body)
		}
		if listed(c) != count {
			t.Error("a file was kept")
		}
	}
	t.Run("a wrong password", func(t *testing.T) {
		refused(t, signOptions{Certificate: me.p12, Password: "hunter3"}, "The password doesn’t open this certificate.")
		refused(t, signOptions{Certificate: me.p12}, "The password doesn’t open this certificate.")
	})
	t.Run("not a certificate", func(t *testing.T) {
		refused(t, signOptions{Certificate: []byte("junk"), Password: p12Password}, "has to be a .p12 or .pfx file")
	})
	t.Run("out of date", func(t *testing.T) {
		for _, warp := range []string{"-24", "24"} {
			old := identity(t, sandbox, "CN=Old", "-w", warp, "-v", "3", "-k", "rsa", "-g", "2048")
			// Not every version of pdfsig signs with such a certificate at all, so
			// either refusal will do. Which is said is tested with the fake.
			refused(t, signOptions{Certificate: old.p12, Password: p12Password}, "This certificate ")
		}
	})
	t.Run("a key that signs wrong", func(t *testing.T) {
		pss := identity(t, sandbox, "CN=Pss", "-v", "12", "-k", "rsa", "-g", "2048", "--pss")
		refused(t, signOptions{Certificate: pss.p12, Password: p12Password}, "This certificate can’t sign PDFs here.")
	})
	t.Run("as a guest", func(t *testing.T) {
		body, _ := json.Marshal(options)
		out := asGuest(t, srv.URL+"/api/guest?tool=sign&unused=", "POST", "/api/pdfs/1-a.pdf/tools/sign", body, map[string][]byte{"1-a.pdf": pdf.Sample(true)}, http.StatusOK)
		if len(out.files) == 0 {
			t.Fatalf("no file: %s", out.result)
		}
		for _, data := range out.files {
			if bytes.HasPrefix(data, pdf.Sample(true)) && len(data) > len(pdf.Sample(true)) {
				return
			}
		}
		t.Errorf("no signed file: %s", out.result)
	})

	// Neither the password nor the certificate is kept, or logged.
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if bytes.Contains(data, []byte("hunter2")) || bytes.Contains(data, me.p12) || strings.Contains(path, "hunter2") {
			t.Errorf("a secret is stored in %s", path)
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
	if got := logged.String(); !strings.Contains(got, "/tools/sign") || strings.Contains(got, "hunter2") {
		t.Errorf("log = %s", got)
	}
}

// A position that does not lead to the table leaves nothing for the signature's
// update to point back to.
func TestSignKeepsThePagesOfAPDFWithAWrongPosition(t *testing.T) {
	sample := pdf.Sample(false)
	src := append(bytes.Clone(sample[:bytes.LastIndex(sample, []byte("startxref"))]), "startxref\n0\n%%EOF\n"...)
	c := signServer(t, &signer{}, "sue-position")
	var f File
	if err := json.Unmarshal(c.call("POST", "/api/pdfs?name=a.pdf", src, 201), &f); err != nil {
		t.Fatal(err)
	}
	raw := c.call("POST", "/api/pdfs/"+f.ID+"/tools/sign", myCertificate, 201)
	var out struct{ Files []struct{ ID string } }
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Files) != 1 {
		t.Fatalf("answer = %s", raw)
	}
	got, err := pdf.Open(c.call("GET", "/api/pdfs/"+out.Files[0].ID, nil, 200))
	if err != nil {
		t.Fatal(err)
	}
	if got.PageCount() != 1 || len(got.SignatureFields(maxSignatures).Fields) != 1 {
		t.Errorf("%d pages and %d signature fields", got.PageCount(), len(got.SignatureFields(maxSignatures).Fields))
	}
}

// pagesReplaced is data with an update that gives its page tree, object 2, other
// kids. Object 80 is one more page.
func pagesReplaced(data []byte, kids string, count int) []byte {
	var b bytes.Buffer
	b.Write(data)
	var before int
	fmt.Sscanf(string(data[bytes.LastIndex(data, []byte("startxref\n"))+len("startxref\n"):]), "%d", &before)
	pages := b.Len()
	fmt.Fprintf(&b, "2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", kids, count)
	page := b.Len()
	b.WriteString("80 0 obj\n<< /Type /Page /Parent 2 0 R >>\nendobj\n")
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n2 1\n%010d 00000 n\r\n80 1\n%010d 00000 n\r\n", pages, page)
	fmt.Fprintf(&b, "trailer\n<< /Size 81 /Root 1 0 R /Prev %d >>\nstartxref\n%d\n%%%%EOF\n", before, xref)
	return b.Bytes()
}

func TestSignKeepsNothingWithAnotherNumberOfPages(t *testing.T) {
	sample := pdf.Sample(false)
	for name, out := range map[string][]byte{
		"fewer": signatureAppended(pagesReplaced(sample, "", 0)),
		"more":  signatureAppended(pagesReplaced(sample, "3 0 R 80 0 R", 2)),
	} {
		t.Run(name, func(t *testing.T) {
			c := signServer(t, &signer{out: out}, "sue-sign")
			id := uploaded(t, c)
			body := c.call("POST", "/api/pdfs/"+id+"/tools/sign", myCertificate, 422)
			if !strings.Contains(string(body), "This PDF has errors, so it can’t be signed safely.") {
				t.Errorf("answer = %s", body)
			}
			if listed(c) != 1 {
				t.Error("a file was kept")
			}
		})
	}
}
