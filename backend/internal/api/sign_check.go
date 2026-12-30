package api

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// Sign check says what can be known about the digital signatures of a PDF:
// whether what was signed is as it was, and whether anything came after. Who
// signed is only what the certificate says, as nothing here can tell whether to
// trust it or ask whether it was revoked.
//
// pdfsig does the cryptography. What it prints has text from the file and the
// certificate in it, which could pass for lines of its own, so it is only taken
// when it reads exactly as expected and agrees with what the file itself says
// (pdf.Signatures).
var _ = registerTool(Tool{
	ID:          "sign-check",
	Access:      Guests,
	Needs:       []native.Tool{native.Certutil{}, native.PDFSig{}},
	KeepsSigned: true, // it only reads
	Protected:   "This PDF is protected, so its signatures can’t be checked here.",
	Limits:      ToolLimits{Time: time.Minute, Pages: maxSignPages},
	Run:         signCheck,
})

// signatureReport is what is said of one signature.
type signatureReport struct {
	Signer       string `json:"signer"` // the common name of the certificate
	Subject      string `json:"subject"`
	Date         string `json:"date"`         // when the signer says it was, or ""
	Integrity    string `json:"integrity"`    // intact | altered | invalid | unknown
	ChangedAfter *bool  `json:"changedAfter"` // nil when that can't be told
	Certificate  string `json:"certificate"`  // expired | not-verified
}

type signatureCheck struct {
	Signatures []signatureReport `json:"signatures"`
	Empty      int               `json:"empty"` // signature fields still to sign
}

func signCheck(ctx context.Context, in *ToolInput) (*ToolResult, error) {
	fields, err := signatureFields(in.Doc)
	if err != nil {
		return nil, err
	}
	report, err := checkSignatures(ctx, in.Runner, in.Data, in.Doc, fields)
	if err != nil {
		return nil, err
	}
	return &ToolResult{Info: report}, nil
}

const unreadableSignatures = "The signatures of this PDF can’t be read reliably."

// signatureFields reads the signature fields of doc, all of them or none.
func signatureFields(doc *pdf.Doc) (pdf.SignatureFields, error) {
	fields := doc.SignatureFields(maxSignatures)
	switch {
	case fields.Signed() > maxSignatures:
		return fields, Refuse("This PDF has more than %d signatures, which is more than can be checked.", maxSignatures)
	case !fields.Complete:
		return fields, Refuse(unreadableSignatures)
	}
	return fields, nil
}

// emptyDatabase makes the certificate database pdfsig asks for.
func emptyDatabase(ctx context.Context, runner native.Runner) (map[string][]byte, error) {
	res, err := runner.Run(ctx, native.Certutil{}, native.Job{Args: []string{"-N", "-d", "sql:out", "--empty-password"}})
	return res.Files, err
}

// checkSignatures runs pdfsig on data, which doc is, with a database that
// trusts nobody. fields are those of doc.
func checkSignatures(ctx context.Context, runner native.Runner, data []byte, doc *pdf.Doc, fields pdf.SignatureFields) (signatureCheck, error) {
	files, err := emptyDatabase(ctx, runner)
	if err != nil {
		return signatureCheck{}, err
	}
	if files == nil {
		files = map[string][]byte{}
	}
	files["a.pdf"] = data
	res, err := runner.Run(ctx, native.PDFSig{}, native.Job{Args: []string{"-nssdir", "sql:in", "in/a.pdf"}, Files: files})
	// Versions differ in what they exit with for a signature that doesn't check
	// out, so the answer is in what it printed.
	var exit *native.ExitError
	if err != nil && !errors.As(err, &exit) {
		return signatureCheck{}, err
	}
	report, ok := readSignatures(fields.Fields, res.Stdout, doc.NamesBreakLines(fields))
	if !ok {
		return signatureCheck{}, Refuse(unreadableSignatures)
	}
	return report, nil
}

// readSignatures puts together the fields of the file and what pdfsig printed.
// There is one report for each signed field; when the text can't be trusted, or
// does not fit the field, it says “unknown” and names nobody. forged says the
// file has names that could have written lines of the text. It fails when there
// is no field to report on, and pdfsig does not plainly say there is none.
func readSignatures(fields []pdf.Signature, out []byte, forged bool) (signatureCheck, bool) {
	blocks, ok := parsePDFSig(out)
	if len(fields) == 0 && !(ok && len(blocks) == 0) {
		return signatureCheck{}, false
	}
	if forged || !ok || len(blocks) != len(fields) {
		blocks = nil
	}
	report := signatureCheck{Signatures: []signatureReport{}}
	for _, f := range fields {
		if !f.Signed {
			report.Empty++
			continue
		}
		s := signatureReport{Integrity: "unknown", Certificate: "not-verified"}
		if f.Sane {
			changed := !f.Whole
			s.ChangedAfter = &changed
		}
		// The block of this field is the one, and only one, over its ranges.
		printed := [4]int{f.Ranges[0], f.Ranges[0] + f.Ranges[1], f.Ranges[2], f.Ranges[2] + f.Ranges[3]}
		match := func(b sigBlock) bool { return b.signed && b.ranges == printed }
		if i := slices.IndexFunc(blocks, match); i >= 0 && !slices.ContainsFunc(blocks[i+1:], match) {
			b := blocks[i]
			s.Signer, s.Subject, s.Date = printable(b.signer), printable(b.subject), b.date
			switch b.status {
			case "Signature is Valid.":
				if f.Sane {
					s.Integrity = "intact"
				}
			case "Digest Mismatch.":
				s.Integrity = "altered"
			case "Signature is Invalid.":
				s.Integrity = "invalid"
			}
			if b.certificate == "Certificate has Expired" {
				s.Certificate = "expired"
			}
		}
		report.Signatures = append(report.Signatures, s)
	}
	return report, true
}

// sigBlock is what pdfsig prints of one signature field.
type sigBlock struct {
	signed              bool
	signer, subject     string
	date                string
	ranges              [4]int // each piece as printed: from, to
	status, certificate string
}

// The lines of a block, in the order they are printed. Each appears once at
// most.
var sigLines = []string{
	"  - Signature Field Name: ",
	"  The signature form field is not signed.",
	"  - Signer Certificate Common Name: ",
	"  - Signer full Distinguished Name: ",
	"  - Signing Time: ",
	"  - Signing Hash Algorithm: ",
	"  - Signature Type: ",
	"  - Signed Ranges: ",
	"  - Total document signed",
	"  - Not total document signed",
	"  - Signature Validation: ",
	"  - Certificate Validation: ",
	"  - Decoding failed",
}

var sigRanges = regexp.MustCompile(`^\[([0-9]+) - ([0-9]+)\], \[([0-9]+) - ([0-9]+)\]$`)

// parsePDFSig reads what pdfsig printed. Anything unexpected makes all of it
// unusable.
func parsePDFSig(out []byte) ([]sigBlock, bool) {
	lines := strings.Split(string(bytes.TrimSuffix(out, []byte("\n"))), "\n")
	if len(lines) == 1 && strings.HasPrefix(lines[0], "File '") && strings.HasSuffix(lines[0], "' does not contain any signatures") {
		return nil, true
	}
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "Digital Signature Info of: ") {
		return nil, false
	}
	var blocks []sigBlock
	last := 0 // the next line of the block has to come from here on
	for _, line := range lines[1:] {
		if line == "Signature #"+strconv.Itoa(len(blocks)+1)+":" {
			blocks = append(blocks, sigBlock{})
			last = 0
			continue
		}
		i := slices.IndexFunc(sigLines, func(start string) bool {
			// Those that end in a space go on with a value.
			return line == start || strings.HasSuffix(start, " ") && strings.HasPrefix(line, start)
		})
		if len(blocks) == 0 || i < last {
			return nil, false
		}
		last = i + 1
		b := &blocks[len(blocks)-1]
		value := strings.TrimPrefix(line, sigLines[i])
		switch sigLines[i] {
		case "  - Signer Certificate Common Name: ":
			b.signed, b.signer = true, value
		case "  - Signer full Distinguished Name: ":
			b.subject = value
		case "  - Signing Time: ":
			// pdfsig runs in UTC. A missing time comes out as the start of 1970.
			if t, err := time.Parse("Jan 2 2006 15:04:05", value); err == nil && t.Year() > 1970 {
				b.date = t.Format(time.RFC3339)
			}
		case "  - Signed Ranges: ":
			m := sigRanges.FindStringSubmatch(value)
			if m == nil {
				return nil, false
			}
			for j := range b.ranges {
				n, err := strconv.Atoi(m[j+1])
				if err != nil {
					return nil, false
				}
				b.ranges[j] = n
			}
		case "  - Signature Validation: ":
			b.signed, b.status = true, value
		case "  - Certificate Validation: ":
			b.certificate = value
		}
	}
	return blocks, true
}

// maxSignerName is the characters kept of a name in a certificate.
const maxSignerName = 200

// printable drops what a name from a certificate could use to pass for
// something else: controls, format characters such as the ones that turn text
// around, and line breaks.
func printable(s string) string {
	runes := []rune(strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "")))
	return string(runes[:min(len(runes), maxSignerName)])
}
