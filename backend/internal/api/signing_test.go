package api

import (
	"bytes"
	"maps"
	"strings"
	"testing"

	"tinypdf/internal/native"
)

// p12Password opens what identity makes.
const p12Password = "p12 hunter2"

// person is a certificate with its key, as someone would bring it.
type person struct{ p12 []byte }

func ran(t *testing.T, s *native.Sandbox, tool native.Tool, job native.Job) map[string][]byte {
	t.Helper()
	res, err := s.Run(t.Context(), tool, job)
	if err != nil {
		t.Fatalf("%s %q: %v\n%s%s", tool.Name(), job.Args, err, res.Stdout, res.Stderr)
	}
	return res.Files
}

// outFiles puts the files of a database where a program changes them.
func outFiles(files map[string][]byte) map[string][]byte {
	in := map[string][]byte{}
	for name, data := range files {
		in["out/"+name] = data
	}
	return in
}

// identity makes a self-signed certificate for subject in a .p12 file, valid
// for a year unless more, certutil options, say otherwise.
func identity(t *testing.T, s *native.Sandbox, subject string, more ...string) person {
	t.Helper()
	return identityNamed(t, s, "me", p12Password, subject, more...)
}

// identityNamed is identity with the name the certificate goes by in the file,
// and the password of the file.
func identityNamed(t *testing.T, s *native.Sandbox, name, password, subject string, more ...string) person {
	t.Helper()
	db := ran(t, s, native.Certutil{}, native.Job{Args: []string{"-N", "-d", "sql:out", "--empty-password"}})
	in := outFiles(db)
	in["noise"] = bytes.Repeat([]byte("not random at all, just a test. "), 64)
	if len(more) == 0 {
		more = []string{"-v", "12", "-k", "rsa", "-g", "2048"}
	}
	args := []string{"-S", "-x", "-n", name, "-s", subject, "-t", "CTu,CTu,CTu", "-Z", "SHA256", "-z", "in/noise", "-d", "sql:out"}
	db = ran(t, s, native.Certutil{}, native.Job{Args: append(args, more...), Files: in})
	if strings.Contains(name, ":") {
		name = "NSS Certificate DB:" + name // or it is read as the name of a token
	}
	made := ran(t, s, native.PK12Util{}, native.Job{
		Args: []string{"-o", "out/id.p12", "-n", name, "-d", "sql:out", "-w", "secret/password"}, Files: outFiles(db),
		Secrets: map[string][]byte{"password": []byte(password + "\n")},
	})
	return person{made["id.p12"]}
}

// sign signs data with pdfsig alone, as another program would have.
func (p person) sign(t *testing.T, s *native.Sandbox, data []byte) []byte {
	t.Helper()
	db := ran(t, s, native.Certutil{}, native.Job{Args: []string{"-N", "-d", "sql:out", "--empty-password"}})
	in := outFiles(db)
	in["id.p12"] = p.p12
	db = ran(t, s, native.PK12Util{}, native.Job{
		Args: []string{"-i", "in/id.p12", "-d", "sql:out", "-w", "secret/password"}, Files: in,
		Secrets: map[string][]byte{"password": []byte(p12Password + "\n")},
	})
	in = maps.Clone(db)
	delete(in, "id.p12")
	in["a.pdf"] = data
	return ran(t, s, native.PDFSig{}, native.Job{Args: []string{"-nssdir", "sql:in", "-add-signature", "-nick", "me", "in/a.pdf", "out/a.pdf"}, Files: in})["a.pdf"]
}
