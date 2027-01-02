package api

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tinypdf/internal/native"
	"tinypdf/internal/pdf"
)

// Protect makes an encrypted copy of a PDF with qpdf: AES-256, with a password
// to open it, restrictions on printing and changing it, or both. The passwords
// are only in the options and in the file qpdf reads them from: they are never
// stored, logged or quoted in an error.

var _ = registerTool(Tool{
	ID:     "protect",
	Access: Guests,
	Needs:  []native.Tool{native.QPDF{}},
	Limits: ToolLimits{Time: time.Minute, Pages: 2000, Files: 1, Output: maxPDFSize},
	Run:    protect,
})

// maxPassword is all an AES-256 PDF takes of a password, in bytes. qpdf would
// cut off the rest without saying so.
const maxPassword = 127

type protectOptions struct {
	OpenPassword  string `json:"openPassword"`
	OwnerPassword string `json:"ownerPassword"`
	BlockPrinting bool   `json:"blockPrinting"`
	BlockChanges  bool   `json:"blockChanges"`
}

// check refuses what can't be done, or wouldn't protect what it says it does.
func (o protectOptions) check() error {
	for _, password := range []string{o.OpenPassword, o.OwnerPassword} {
		if len(password) > maxPassword {
			return Refuse("A password can take up to %d bytes. Accented letters and symbols take more than one.", maxPassword)
		}
		// qpdf reads its file of arguments one to a line, so a line break in a
		// password would add an option of its own. RuneError stands for bytes
		// that were not valid text.
		if strings.ContainsFunc(password, func(r rune) bool { return unicode.IsControl(r) || r == utf8.RuneError }) {
			return Refuse("A password can’t contain line breaks, tabs or other control characters.")
		}
	}
	blocked := o.BlockPrinting || o.BlockChanges
	switch {
	case !blocked && o.OpenPassword == "":
		return Refuse("Set a password to open, or choose something to block.")
	case blocked && o.OwnerPassword == "":
		return Refuse("Blocking needs an owner password. It’s what lifts the restrictions.")
	case blocked && o.OwnerPassword == o.OpenPassword:
		return Refuse("The owner password has to be different from the password to open.")
	}
	return nil
}

// arguments is the file qpdf reads the encryption from, one argument to a line.
func (o protectOptions) arguments() []byte {
	owner := o.OwnerPassword
	if owner == "" {
		// qpdf refuses an empty one next to a password to open, and whoever
		// opens the file may do everything with it anyway.
		owner = o.OpenPassword
	}
	args := []string{"--encrypt", "--user-password=" + o.OpenPassword, "--owner-password=" + owner, "--bits=256"}
	if o.BlockPrinting {
		args = append(args, "--print=none")
	}
	if o.BlockChanges {
		args = append(args, "--modify=none")
	}
	return []byte(strings.Join(append(args, "--"), "\n") + "\n")
}

func protect(ctx context.Context, in *ToolInput) (*ToolResult, error) {
	var opts protectOptions
	if err := in.Options(&opts); err != nil {
		return nil, err
	}
	if err := opts.check(); err != nil {
		return nil, err
	}
	// qpdf reads the tables alone, so it gets a complete one.
	data, err := in.Doc.Repaired()
	if err != nil {
		return nil, err
	}
	res, err := in.Runner.Run(ctx, native.QPDF{}, native.Job{
		// A file qpdf had to repair ends in a warning, and still counts.
		Args:    []string{"--warning-exit-0", "@secret/args", "in/a.pdf", "out/a.pdf"},
		Files:   map[string][]byte{"a.pdf": data},
		Secrets: map[string][]byte{"args": opts.arguments()},
	})
	if err != nil {
		return nil, err
	}
	// A file that isn't protected must never be kept as if it were.
	out, ok := res.Files["a.pdf"]
	if !ok {
		return nil, errors.New("protect: qpdf wrote nothing")
	}
	if _, err := pdf.Open(out); !errors.Is(err, pdf.ErrEncrypted) {
		return nil, errors.New("protect: the result is not encrypted")
	}
	return &ToolResult{Files: []NewFile{{in.Base() + "-protected", out}}}, nil
}
