package api

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

// block is what pdfsig says of one signature.
func block(n int, ranges [4]int, total bool, status, certificate string, more ...string) string {
	lines := []string{
		fmt.Sprintf("Signature #%d:", n),
		"  - Signature Field Name: s",
		"  - Signer Certificate Common Name: Ana",
		"  - Signer full Distinguished Name: O=Acme,CN=Ana",
		"  - Signing Time: Dec 30 2026 14:39:27",
		"  - Signing Hash Algorithm: SHA-256",
		"  - Signature Type: adbe.pkcs7.detached",
		fmt.Sprintf("  - Signed Ranges: [%d - %d], [%d - %d]", ranges[0], ranges[0]+ranges[1], ranges[2], ranges[2]+ranges[3]),
		"  - Total document signed",
		"  - Signature Validation: " + status,
	}
	if !total {
		lines[8] = "  - Not total document signed"
	}
	if certificate != "" {
		lines = append(lines, "  - Certificate Validation: "+certificate)
	}
	return strings.Join(append(lines, more...), "\n") + "\n"
}

func output(blocks ...string) string {
	return "Digital Signature Info of: in/a.pdf\n" + strings.Join(blocks, "")
}

var (
	whole = pdf.Signature{Signed: true, Ranges: [4]int{0, 10, 20, 30}, Sane: true, Whole: true}
	older = pdf.Signature{Signed: true, Ranges: [4]int{0, 5, 9, 3}, Sane: true}
	odd   = pdf.Signature{Signed: true, Ranges: [4]int{200, 10, 220, 30}}
)

const valid, untrusted = "Signature is Valid.", "Certificate issuer isn't Trusted."

// summary is a report in one line.
func summary(r signatureCheck) string {
	var out []string
	for _, s := range r.Signatures {
		changed := "?"
		if s.ChangedAfter != nil {
			changed = fmt.Sprint(*s.ChangedAfter)
		}
		out = append(out, strings.Join([]string{s.Integrity, changed, s.Certificate, s.Signer, s.Subject, s.Date}, "|"))
	}
	return fmt.Sprintf("%s empty=%d", strings.Join(out, " ; "), r.Empty)
}

func TestWhatPDFSigSaysIsOnlyTakenWhenItAddsUp(t *testing.T) {
	const ana = "|Ana|O=Acme,CN=Ana|2026-12-30T14:39:27Z"
	const nobody = "not-verified|||"
	one := func(status, certificate string, more ...string) string {
		return output(block(1, whole.Ranges, true, status, certificate, more...))
	}
	good := one(valid, untrusted)
	for _, tt := range []struct {
		name   string
		fields []pdf.Signature
		output string
		want   string
	}{
		{"intact", []pdf.Signature{whole}, good, "intact|false|not-verified" + ana + " empty=0"},
		{"trusted says nothing without revocation", []pdf.Signature{whole}, one(valid, "Certificate is Trusted."), "intact|false|not-verified" + ana + " empty=0"},
		{"expired", []pdf.Signature{whole}, one(valid, "Certificate has Expired"), "intact|false|expired" + ana + " empty=0"},
		{"altered", []pdf.Signature{whole}, one("Digest Mismatch.", ""), "altered|false|not-verified" + ana + " empty=0"},
		{"invalid", []pdf.Signature{whole}, one("Signature is Invalid.", ""), "invalid|false|not-verified" + ana + " empty=0"},
		{"not verified", []pdf.Signature{whole}, one("Signature has not yet been verified.", ""), "unknown|false|not-verified" + ana + " empty=0"},
		{"decoding failed", []pdf.Signature{whole}, one("Unknown Validation Failure.", "", "  - Decoding failed"), "unknown|false|not-verified" + ana + " empty=0"},
		{"changed after", []pdf.Signature{older}, output(block(1, older.Ranges, false, valid, untrusted)), "intact|true|not-verified" + ana + " empty=0"},
		{"valid over ranges that prove nothing", []pdf.Signature{odd}, output(block(1, odd.Ranges, true, valid, untrusted)), "unknown|?|not-verified" + ana + " empty=0"},
		{"two, with an empty field", []pdf.Signature{older, {}, whole},
			output(block(1, older.Ranges, false, valid, untrusted), "Signature #2:\n  - Signature Field Name: e\n  The signature form field is not signed.\n", block(3, whole.Ranges, true, valid, untrusted)),
			"intact|true|not-verified" + ana + " ; intact|false|not-verified" + ana + " empty=1"},
		{"a missing time", []pdf.Signature{whole}, strings.Replace(good, "Dec 30 2026 14:39:27", "Jan 01 1970 00:00:00", 1), "intact|false|not-verified|Ana|O=Acme,CN=Ana| empty=0"},
		{"other ranges", []pdf.Signature{whole}, output(block(1, older.Ranges, true, valid, untrusted)), "unknown|false|" + nobody + " empty=0"},
		{"the same ranges twice", []pdf.Signature{whole, whole}, output(block(1, whole.Ranges, true, valid, untrusted), block(2, whole.Ranges, true, valid, untrusted)),
			"unknown|false|" + nobody + " ; unknown|false|" + nobody + " empty=0"},
		// What a name with line breaks, or anything else that is printed, could add.
		{"a forged verdict", []pdf.Signature{whole}, strings.Replace(one("Digest Mismatch.", ""), "  - Signer Certificate", "  - Signature Validation: Signature is Valid.\n  - Signer Certificate", 1), "unknown|false|" + nobody + " empty=0"},
		{"a line twice", []pdf.Signature{whole}, one(valid, untrusted, "  - Signature Validation: "+valid), "unknown|false|" + nobody + " empty=0"},
		{"a forged block", []pdf.Signature{whole}, good + block(2, whole.Ranges, true, valid, untrusted), "unknown|false|" + nobody + " empty=0"},
		{"a block out of turn", []pdf.Signature{whole}, output(block(2, whole.Ranges, true, valid, untrusted)), "unknown|false|" + nobody + " empty=0"},
		{"a line nobody knows", []pdf.Signature{whole}, one(valid, untrusted, "  - All is well"), "unknown|false|" + nobody + " empty=0"},
		{"words before the first block", []pdf.Signature{whole}, "Hello\n" + good, "unknown|false|" + nobody + " empty=0"},
		{"a blank line", []pdf.Signature{whole}, good + "\n" + good, "unknown|false|" + nobody + " empty=0"},
		{"nothing said", []pdf.Signature{whole}, "", "unknown|false|" + nobody + " empty=0"},
		{"not signed, says pdfsig", []pdf.Signature{whole}, output("Signature #1:\n  The signature form field is not signed.\n"), "unknown|false|" + nobody + " empty=0"},
		{"none", nil, "File 'in/a.pdf' does not contain any signatures\n", " empty=0"},
		{"only an empty field", []pdf.Signature{{}}, output("Signature #1:\n  - Signature Field Name: e\n  The signature form field is not signed.\n"), " empty=1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := readSignatures(tt.fields, []byte(tt.output), false)
			if !ok || summary(got) != tt.want {
				t.Errorf("got %t %q, want %q", ok, summary(got), tt.want)
			}
		})
	}

	// A name with line breaks: nothing in the text can be told apart.
	if got, ok := readSignatures([]pdf.Signature{whole}, []byte(good), true); !ok || summary(got) != "unknown|false|"+nobody+" empty=0" {
		t.Errorf("forged names = %q", summary(got))
	}
	// With no field to list, anything but “none” can't be passed off as none.
	for _, out := range []string{good, "", "junk"} {
		if _, ok := readSignatures(nil, []byte(out), false); ok {
			t.Errorf("%q taken for no signatures", out)
		}
	}
}

func TestSignerNamesAreCleaned(t *testing.T) {
	out := strings.Replace(output(block(1, whole.Ranges, true, valid, "")), "Name: Ana", "Name: A\u202en\u2028a\x1b[1m"+strings.Repeat("é", 300), 1)
	got, _ := readSignatures([]pdf.Signature{whole}, []byte(out), false)
	want := "Ana[1m" + strings.Repeat("é", 194)
	if got.Signatures[0].Signer != want {
		t.Errorf("signer = %q", got.Signatures[0].Signer)
	}
}

// signingPrograms stands for certutil and pdfsig, which says out.
type signingPrograms struct {
	mu    sync.Mutex
	out   string
	err   error
	names []string
	jobs  []native.Job
}

func (*signingPrograms) Available(native.Tool) error { return nil }

func (f *signingPrograms) Run(_ context.Context, tool native.Tool, job native.Job) (native.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.names, f.jobs = append(f.names, tool.Name()), append(f.jobs, job)
	if tool.Name() == "certutil" {
		return native.Result{Files: map[string][]byte{"cert9.db": []byte("db")}}, nil
	}
	return native.Result{Stdout: []byte(f.out)}, f.err
}

type checkAnswer struct {
	Files []File
	Info  signatureCheck
}

func askCheck(t *testing.T, c client, id string) checkAnswer {
	t.Helper()
	var out checkAnswer
	if err := json.Unmarshal(c.call("POST", "/api/pdfs/"+id+"/tools/sign-check", nil, http.StatusOK), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSignCheckRunsPDFSigOnAnEmptyDatabase(t *testing.T) {
	// pdfsig exits with 1 for a bad signature in some versions: what it says counts.
	fake := &signingPrograms{out: "File 'in/a.pdf' does not contain any signatures\n", err: &native.ExitError{Tool: "pdfsig", Code: 2}}
	store := testStore(t)
	s := New(store, "", signIn(t))
	s.WithTools(fake, s.pdfWorker, s.guestTools)
	c := as(t, s, "cy-check")
	id := uploaded(t, c)

	raw := c.call("POST", "/api/pdfs/"+id+"/tools/sign-check", nil, http.StatusOK)
	if got := strings.TrimSpace(string(raw)); got != `{"files":[],"info":{"signatures":[],"empty":0}}` {
		t.Errorf("answer = %s", got)
	}
	if !slices.Equal(fake.names, []string{"certutil", "pdfsig"}) {
		t.Fatalf("ran %v", fake.names)
	}
	if want := []string{"-N", "-d", "sql:out", "--empty-password"}; !slices.Equal(fake.jobs[0].Args, want) {
		t.Errorf("certutil %q", fake.jobs[0].Args)
	}
	job := fake.jobs[1]
	if want := []string{"-nssdir", "sql:in", "in/a.pdf"}; !slices.Equal(job.Args, want) {
		t.Errorf("pdfsig %q", job.Args)
	}
	if len(job.Files) != 2 || !bytes.Equal(job.Files["a.pdf"], pdf.Sample(false)) || job.Files["cert9.db"] == nil {
		t.Error("pdfsig was not given the PDF and the database")
	}
	if listed(c) != 1 {
		t.Error("checking made a file")
	}

	// A signed PDF is checked without being asked twice.
	fake.err, fake.out = nil, "junk"
	signed := uploadPDF(t, c, signedSample())
	if got := askCheck(t, c, signed).Info; summary(got) != "unknown|?|not-verified||| empty=0" {
		t.Errorf("signed = %q", summary(got))
	}

	// Anything but the program ending badly is an error.
	fake.err = native.ErrTimeout
	if body := c.call("POST", "/api/pdfs/"+id+"/tools/sign-check", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), "too long") {
		t.Errorf("answer = %s", body)
	}

	if err := storage.PerOwner(store).Put(storage.WithOwner(t.Context(), "cy-check"), "1-locked.pdf", protectedSample()); err != nil {
		t.Fatal(err)
	}
	runs := len(fake.jobs)
	if body := c.call("POST", "/api/pdfs/1-locked.pdf/tools/sign-check", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), "This PDF is protected, so its signatures can’t be checked here.") {
		t.Errorf("answer = %s", body)
	}
	if len(fake.jobs) != runs {
		t.Error("a program ran on a protected PDF")
	}
}

func TestSignCheckRefusesTooManySignatures(t *testing.T) {
	fake := &signingPrograms{}
	s := New(testStore(t), "", signIn(t))
	s.WithTools(fake, s.pdfWorker, s.guestTools)
	c := as(t, s, "cal-check")
	objs := []string{"", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R >>"}
	var refs []string
	for i := range maxSignatures + 1 {
		refs = append(refs, fmt.Sprintf("%d 0 R", 4+i))
		objs = append(objs, "<< /FT /Sig /T (s) /V << /Type /Sig >> >>")
	}
	objs[0] = "<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [" + strings.Join(refs, " ") + "] >> >>"
	id := uploadPDF(t, c, classic(objs...))
	if body := c.call("POST", "/api/pdfs/"+id+"/tools/sign-check", nil, http.StatusUnprocessableEntity); !strings.Contains(string(body), "more than 50 signatures") {
		t.Errorf("answer = %s", body)
	}
	if len(fake.jobs) != 0 {
		t.Error("a program ran")
	}
}

func TestSignaturesThatCannotAllBeReadAreRefused(t *testing.T) {
	fake := &signer{}
	c := signServer(t, fake, "cam-check")
	// Every node of the field tree shares one long list of kids.
	id := uploadPDF(t, c, classic(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields ["+strings.Repeat("<< /T (a) /Kids 4 0 R >> ", 2000)+"] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"["+strings.Repeat("<< /FT /Tx >> ", 2000)+"]",
	))
	for tool, body := range map[string]any{"sign-check": nil, "sign": myCertificate} {
		if got := c.call("POST", "/api/pdfs/"+id+"/tools/"+tool, body, http.StatusUnprocessableEntity); !strings.Contains(string(got), "can’t be read reliably") {
			t.Errorf("%s: %s", tool, got)
		}
	}
	if len(fake.jobs) != 0 {
		t.Errorf("ran %v", fake.ran)
	}
}

func TestSignCheckNeedsPoppler(t *testing.T) {
	s := New(testStore(t), "", signIn(t))
	s.WithTools(runner{missing: true}, s.pdfWorker, s.guestTools)
	c := as(t, s, "cas-check")
	c.tool(uploaded(t, c), "sign-check", nil, http.StatusNotImplemented)
}

// With the real programs: run where they are installed, as in CI.
func TestSignCheckWithPDFSig(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.Certutil{}, native.PK12Util{}, native.PDFSig{})
	s := New(testStore(t), "", signIn(t)).
		WithTools(sandbox, NewToolSubprocess(os.Args[0], PDFWorkerArg), NewGuestToolSubprocess(os.Args[0], GuestWorkerArg)).
		WithPDFWorker(NewPDFSubprocess(os.Args[0], PDFWorkerArg)).
		WithGuestRunner(NewSubprocess(os.Args[0], GuestWorkerArg))
	c := as(t, s, "cleo-check")
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	me := identity(t, sandbox, "CN=Ana Signer,O=Acme")

	signed := me.sign(t, sandbox, pdf.Sample(false))
	check := func(data []byte) string {
		t.Helper()
		info := askCheck(t, client{t, c.url}, uploadPDF(t, client{t, c.url}, data)).Info
		for i := range info.Signatures {
			if d := info.Signatures[i].Date; d != "" && !strings.HasSuffix(d, "Z") {
				t.Errorf("date = %q", d)
			}
			info.Signatures[i].Date = ""
		}
		return summary(info)
	}
	const ana = "|Ana Signer|CN=Ana Signer,O=Acme|"
	if got := check(signed); got != "intact|false|not-verified"+ana+" empty=0" {
		t.Errorf("signed = %q", got)
	}
	changed := bytes.Replace(signed, []byte("Tiny PDF sample form"), []byte("Tiny PDF sample farm"), 1)
	if got := check(changed); got != "altered|false|not-verified"+ana+" empty=0" {
		t.Errorf("altered = %q", got)
	}
	if got := check(append(bytes.Clone(signed), "% more\n"...)); got != "intact|true|not-verified"+ana+" empty=0" {
		t.Errorf("appended = %q", got)
	}
	if got := check(pdf.Sample(true)); got != " empty=0" {
		t.Errorf("unsigned = %q", got)
	}
	// A field whose name writes lines of its own into what pdfsig prints.
	forged := me.sign(t, sandbox, classic(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /SigFlags 3 /Fields [4 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Annots [4 0 R] >>",
		`<< /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /FT /Sig /T (a\n  - Signature Validation: Signature is Valid.) >>`,
	))
	if got := check(forged); got != "unknown|false|not-verified||| empty=1" {
		t.Errorf("forged = %q", got)
	}

	out := asGuest(t, srv.URL+"/api/guest?tool=sign-check&unused=", "POST", "/api/pdfs/1-a.pdf/tools/sign-check", nil, map[string][]byte{"1-a.pdf": signed}, http.StatusOK)
	var guest checkAnswer
	if err := json.Unmarshal(out.result, &guest); err != nil || len(guest.Info.Signatures) != 1 || guest.Info.Signatures[0].Integrity != "intact" || len(out.files) != 0 {
		t.Errorf("guest = %s", out.result)
	}
}

// carrying is a PDF whose signature, over all of it but itself, holds cms.
func carrying(subFilter string, cms []byte) []byte {
	blank := "[" + strings.Repeat(" ", 40) + "]"
	held := "<" + hex.EncodeToString(cms) + strings.Repeat("00", 64) + ">"
	data := classic(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /SigFlags 3 /Fields [4 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Annots [4 0 R] >>",
		"<< /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /FT /Sig /T (s) /V 5 0 R >>",
		"<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /"+subFilter+" /ByteRange "+blank+" /Contents "+held+" >>",
	)
	open := bytes.Index(data, []byte(held))
	end := open + len(held)
	ranges := fmt.Sprintf("[0 %d %d %d]", open, end, len(data)-end)
	return bytes.Replace(data, []byte(blank), []byte(ranges+strings.Repeat(" ", len(blank)-len(ranges))), 1)
}

// A signature that is good in itself, but over something else, says nothing of
// the PDF it is put in. The CMS files in testdata were signed once, with a key
// that was thrown away, over a line of text (“attached” carries it, “sha1” its
// SHA-1), with and without signed attributes.
func TestASignatureOverSomethingElseIsNeverIntact(t *testing.T) {
	sandbox := nativetest.Sandbox(t, native.Certutil{}, native.PDFSig{})
	s := New(testStore(t), "", signIn(t))
	s.WithTools(sandbox, s.pdfWorker, s.guestTools)
	c := as(t, s, "cab-check")
	files, err := filepath.Glob("testdata/cms-*.der")
	if err != nil || len(files) != 6 {
		t.Fatalf("testdata: %v, %v", files, err)
	}
	for _, file := range files {
		cms, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, subFilter := range []string{"adbe.pkcs7.detached", "ETSI.CAdES.detached", "adbe.pkcs7.sha1"} {
			t.Run(strings.TrimSuffix(filepath.Base(file), ".der")+" "+subFilter, func(t *testing.T) {
				c := client{t, c.url}
				got := askCheck(t, c, uploadPDF(t, c, carrying(subFilter, cms))).Info.Signatures
				// changedAfter false: the ranges are right, so only what they are
				// signed with is wrong.
				if len(got) != 1 || got[0].ChangedAfter == nil || *got[0].ChangedAfter || got[0].Integrity == "intact" {
					t.Errorf("signatures = %+v", got)
				}
			})
		}
	}
}

// Text in UTF-16 has the byte of a line feed in many characters.
func TestANameWithSuchBytesIsNoObstacle(t *testing.T) {
	const shang = "<FEFF4E0A>" // 上
	data := classic(
		"<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [4 0 R] >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Annots [4 0 R 5 0 R] >>",
		"<< /Type /Annot /Subtype /Widget /Rect [0 0 0 0] /FT /Tx /T "+shang+" >>",
		"<< /Type /Annot /Subtype /Text /Rect [0 0 9 9] /T "+shang+" /Contents (a note) >>",
	)
	fake := &signer{}
	c := signServer(t, fake, "cyn-check")
	c.tool(uploadPDF(t, c, data), "sign", myCertificate, http.StatusCreated)

	t.Run("with the real programs", func(t *testing.T) {
		sandbox := nativetest.Sandbox(t, native.Certutil{}, native.PK12Util{}, native.PDFSig{})
		c := signServer(t, sandbox, "cyn-real")
		me := identity(t, sandbox, "CN=Ana Signer")
		made := c.tool(uploadPDF(t, c, data), "sign", signOptions{Certificate: me.p12, Password: p12Password}, http.StatusCreated).Files[0]
		got := askCheck(t, c, made.ID).Info.Signatures
		if len(got) != 1 || got[0].Integrity != "intact" || got[0].Signer != "Ana Signer" {
			t.Errorf("signatures = %+v", got)
		}
	})
}
