package api

import (
	"errors"
	"os"
	"syscall"
	"testing"

	"tinypdf/internal/native"
)

// In the container the server is the first process, which inherits the guard of
// a tool whose worker was killed. This test takes that place.
func TestAKilledWorkerLeavesNoProcesses(t *testing.T) {
	sandbox := native.NewSandbox()
	if err := sandbox.Check(); err != nil {
		if os.Getenv("TINYPDF_REQUIRE_TOOLS") != "" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	const setChildSubreaper = 36
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, setChildSubreaper, 1, 0); errno != 0 {
		t.Skip(errno)
	}
	defer syscall.RawSyscall(syscall.SYS_PRCTL, setChildSubreaper, 0, 0)

	s := New(testStore(t), "", signIn(t)).WithTools(sandbox, NewToolSubprocess(os.Args[0], PDFWorkerArg), nil)
	id := uploaded(t, as(t, s, "reap-tools"))
	killWhileRunning(t, s, "reap-tools", id)

	if pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil); !errors.Is(err, syscall.ECHILD) {
		t.Errorf("a process is left: %d, %v", pid, err)
	}
}
