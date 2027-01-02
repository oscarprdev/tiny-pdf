package api

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// Sign adds a digital signature to a copy of a PDF, with the certificate and
// key in a .p12 file, using pdfsig. The signature is an update appended to the
// file, so those it had stay valid.
//
// The certificate and its password are in the options and, while a program
// needs them, in the folder of its run. They are never in arguments, logs,
// errors or storage. The key goes from one run to the next in a database without
// a password, which is as private as those folders.
var _ = registerTool(Tool{
	ID:          "sign",
	Access:      Guests,
	Needs:       []native.Tool{native.Certutil{}, native.PK12Util{}, native.PDFSig{}},
	KeepsSigned: true, // what it had signed stays as it was
	Protected:   protectedSigning,
	Limits:      ToolLimits{Time: time.Minute, Pages: maxSignPages, Files: 1, Output: maxPDFSize},
	Run:         sign,
})

// signerName is what the certificate is called for the run of pdfsig, whatever
// it was called in the file.
const signerName = "tinypdf-signer"

const (
	cannotSign     = "This certificate can’t sign PDFs here."
	cannotReadCert = "This isn’t a certificate file that can be read here. It has to be a .p12 or .pfx file."
)

type signOptions struct {
	Certificate []byte `json:"certificate"` // a .p12 or .pfx file
	Password    string `json:"password"`
}

// check refuses what is wrong before any program is given it.
func (o signOptions) check() error {
	switch {
	case len(o.Certificate) == 0:
		return Refuse("Choose your certificate file.")
	case len(o.Certificate) > maxCertificate:
		return Refuse("A certificate file can take up to %d KB.", maxCertificate>>10)
	case len(o.Password) > maxCertificatePassword:
		return Refuse("A password can take up to %d bytes.", maxCertificatePassword)
	// pk12util reads it up to the end of its line. RuneError stands for bytes
	// that were not valid text.
	case strings.ContainsFunc(o.Password, func(r rune) bool { return unicode.IsControl(r) || r == utf8.RuneError }):
		return Refuse("A password can’t contain line breaks, tabs or other control characters.")
	}
	return nil
}

// signedInfo is what the page is told of the signature made.
type signedInfo struct {
	Signer string `json:"signer"`
	Date   string `json:"date"`
}

func sign(ctx context.Context, in *ToolInput) (*ToolResult, error) {
	var opts signOptions
	if err := in.Options(&opts); err != nil {
		return nil, err
	}
	if err := opts.check(); err != nil {
		return nil, err
	}
	fields, err := signatureFields(in.Doc)
	if err != nil {
		return nil, err
	}
	signed := fields.Signed()
	switch {
	case in.Doc.NoChangesAllowed():
		return nil, Refuse("This PDF was certified so that nothing can be added to it, not even a signature.")
	case in.Doc.NamesBreakLines(fields):
		// What pdfsig said of the result couldn't be checked.
		return nil, Refuse("This PDF has names with line breaks in them, so it can’t be signed here.")
	case signed >= maxSignatures:
		return nil, Refuse("This PDF has %d signatures, which is as many as can be checked.", signed)
	}

	db, err := signingDatabase(ctx, in.Runner, opts)
	if err != nil {
		return nil, err
	}
	// pdfsig points its update back to the table of the file it is given.
	src, err := in.Doc.Repaired()
	if err != nil {
		return nil, err
	}
	db["a.pdf"] = src
	res, err := in.Runner.Run(ctx, native.PDFSig{}, native.Job{
		Args:  []string{"-nssdir", "sql:in", "-add-signature", "-nick", signerName, "-digest", "SHA256", "in/a.pdf", "out/a.pdf"},
		Files: db,
	})
	if errors.Is(err, native.ErrFailed) {
		return nil, Refuse(cannotSign)
	}
	if err != nil {
		return nil, err
	}

	// pdfsig does not fail at everything that goes wrong, so the file it wrote is
	// checked like any other before it is kept as signed.
	out := res.Files["a.pdf"]
	if len(out) <= len(in.Data) || !bytes.HasPrefix(out, in.Data) {
		return nil, Refuse(cannotSign)
	}
	made, err := pdf.Open(out)
	if err != nil {
		return nil, Refuse(cannotSign)
	}
	if made.PageCount() != in.Doc.PageCount() {
		return nil, Refuse("This PDF has errors, so it can’t be signed safely.")
	}
	after := made.SignatureFields(maxSignatures)
	if !after.Complete || after.Signed() != signed+1 {
		return nil, Refuse(cannotSign)
	}
	report, err := checkSignatures(ctx, in.Runner, out, made, after)
	if err != nil {
		return nil, err
	}
	// The new one is the one with nothing after it.
	last := slices.IndexFunc(report.Signatures, func(s signatureReport) bool { return s.ChangedAfter != nil && !*s.ChangedAfter })
	if last < 0 || report.Signatures[last].Integrity != "intact" {
		return nil, Refuse(cannotSign)
	}
	added := report.Signatures[last]
	if added.Certificate == "expired" {
		return nil, Refuse("This certificate isn’t valid today: it has expired or hasn’t started yet.")
	}
	return &ToolResult{
		Files: []NewFile{{in.Base() + "-signed", out}},
		Info:  signedInfo{Signer: added.Signer, Date: added.Date},
	}, nil
}

// signingDatabase puts the certificate and key of the file in a database, under
// signerName.
func signingDatabase(ctx context.Context, runner native.Runner, opts signOptions) (map[string][]byte, error) {
	db, err := emptyDatabase(ctx, runner)
	if err != nil {
		return nil, err
	}
	// The database a program changes is in out/, which is what comes back.
	changing := func(db map[string][]byte) map[string][]byte {
		files := map[string][]byte{}
		for name, data := range db {
			files["out/"+name] = data
		}
		return files
	}

	files := changing(db)
	files["id.p12"] = opts.Certificate
	res, err := runner.Run(ctx, native.PK12Util{}, native.Job{
		Args:    []string{"-i", "in/id.p12", "-d", "sql:out", "-w", "secret/password"},
		Files:   files,
		Secrets: map[string][]byte{"password": []byte(opts.Password + "\n")},
	})
	if errors.Is(err, native.ErrFailed) {
		if bytes.Contains(res.Stderr, []byte("SEC_ERROR_BAD_PASSWORD")) {
			return nil, Refuse("The password doesn’t open this certificate.")
		}
		return nil, Refuse(cannotReadCert)
	}
	if err != nil {
		return nil, err
	}
	db = res.Files

	res, err = runner.Run(ctx, native.Certutil{}, native.Job{Args: []string{"-L", "-d", "sql:in"}, Files: db})
	if err != nil {
		return nil, err
	}
	name, err := certificateWithKey(res.Stdout)
	if err != nil || name == signerName {
		return db, err
	}
	// Without the name of the database before it, a colon is read as naming
	// another one.
	const token = "NSS Certificate DB:"
	if strings.Contains(name, ":") && !strings.HasPrefix(name, token) {
		name = token + name
	}
	// The listing pads names with spaces, so any a name ends in are tried.
	for range maxTrailingSpaces + 1 {
		res, err = runner.Run(ctx, native.Certutil{}, native.Job{
			Args:  []string{"--rename", "-d", "sql:out", "-n", name, "--new-n", signerName},
			Files: changing(db),
		})
		if !errors.Is(err, native.ErrFailed) {
			return res.Files, err
		}
		name += " "
	}
	return nil, Refuse("The name of the certificate in this file can’t be used here.")
}

// A line of “certutil -L”: the name of a certificate, then how far it is trusted
// for three uses, where u says its key is there too.
var certificateLine = regexp.MustCompile(`^(.*?) +([A-Za-z]*,[A-Za-z]*,[A-Za-z]*) *$`)

// certificateWithKey is the name of the one certificate whose key is there. The
// name “certutil -K” gives is that of the key, which may be another.
func certificateWithKey(listing []byte) (string, error) {
	var names []string
	for _, line := range strings.Split(string(listing), "\n") {
		if m := certificateLine.FindStringSubmatch(line); m != nil && strings.Contains(m[2], "u") {
			names = append(names, m[1])
		}
	}
	switch len(names) {
	case 0:
		return "", Refuse("This file has no private key, so it can’t sign.")
	case 1:
		return names[0], nil
	}
	return "", Refuse("This file holds more than one key. Use one with a single certificate.")
}
