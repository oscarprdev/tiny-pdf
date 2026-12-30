package native_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"tinypdf/internal/native"
	"tinypdf/internal/native/nativetest"
)

// opened counts how often a file is opened from now on, until it is asked.
func opened(t *testing.T, name string) func() int {
	t.Helper()
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := syscall.InotifyAddWatch(fd, name, syscall.IN_OPEN); err != nil {
		t.Fatal(err)
	}
	return func() int {
		defer syscall.Close(fd)
		// Equal events in a row are kept as one, so this is one or none.
		n, err := syscall.Read(fd, make([]byte, 4096))
		if err != nil && !errors.Is(err, syscall.EAGAIN) {
			t.Fatal(err)
		}
		return max(n, 0) / syscall.SizeofInotifyEvent
	}
}

// Most of what LibreOffice does with a linked file never shows in the PDF, so
// this looks at whether the file is opened at all.
func TestADocumentPullsInNoLocalFile(t *testing.T) {
	s := nativetest.Sandbox(t, native.LibreOffice{})
	const marker = "MARKER"
	dir := t.TempDir()
	picture, private := filepath.Join(dir, "dot.png"), filepath.Join(dir, "private.txt")
	os.WriteFile(picture, dot(), 0o600)
	os.WriteFile(private, []byte(marker), 0o600)

	// A stand-in for the server, with its secret in its environment.
	server := exec.Command("/bin/sleep", "300")
	server.Env = []string{"DATABASE_URL=" + marker}
	read := exec.Command("/bin/cat")
	if os.Getuid() == 0 { // Unshut has to be able to read all three
		nativetest.Lend(t, dir, picture, private)
		ordinary := &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: nativetest.Nobody, Gid: nativetest.Nobody}}
		server.SysProcAttr, read.SysProcAttr = ordinary, ordinary
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { server.Process.Kill(); server.Wait() }()
	environ := fmt.Sprintf("/proc/%d/environ", server.Process.Pid)
	time.Sleep(200 * time.Millisecond) // it is empty until the program is loaded
	read.Args = append(read.Args, environ)
	if data, err := read.Output(); !bytes.Contains(data, []byte(marker)) {
		t.Fatalf("control: %q, %v", data, err)
	}

	for _, secret := range []string{picture, private, environ} {
		docs := linking(t, "file://"+secret)
		times := opened(t, secret)
		nativetest.Unshut(t, "img.html", docs["img.html"])
		if times() == 0 {
			t.Errorf("%s is not even opened outside, so this proves nothing", secret)
		}
		for name, data := range docs {
			for _, office := range []native.Tool{native.LibreOffice{}, loose{}} {
				times := opened(t, secret)
				out := file(t, run(t, s, office, convert(name, "pdf", data)), strings.TrimSuffix(name, filepath.Ext(name))+".pdf")
				if times() != 0 {
					t.Errorf("%s with %T opened %s", name, office, secret)
				}
				if got := text(t, out); strings.Contains(got, marker) || !strings.Contains(got, "text") {
					t.Errorf("%s with %T and %s: %q", name, office, secret, got)
				}
			}
		}
	}
}
