package native

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func tryCalls(say func(string, error)) {
	try := func(name string, nr, a, b, c uintptr) {
		var err error
		if _, _, errno := syscall.RawSyscall(nr, a, b, c); errno != 0 {
			err = errno
		}
		say(name, err)
	}
	params := make([]byte, 256)
	try("io_uring", sysIoUringSetup, 1, uintptr(unsafe.Pointer(&params[0])), 0)
	try("setpgid", syscall.SYS_SETPGID, 0, 0, 0)
	try("setsid", syscall.SYS_SETSID, 0, 0, 0)
	try("unshare", syscall.SYS_UNSHARE, syscall.CLONE_NEWUSER, 0, 0)
	try("inet", syscall.SYS_SOCKET, syscall.AF_INET, syscall.SOCK_STREAM, 0)
	try("inet6", syscall.SYS_SOCKET, syscall.AF_INET6, syscall.SOCK_DGRAM, 0)
	try("netlink", syscall.SYS_SOCKET, syscall.AF_NETLINK, syscall.SOCK_RAW, 0)
	try("packet", syscall.SYS_SOCKET, syscall.AF_PACKET, syscall.SOCK_RAW, 0)
}

func landlocked() bool {
	rules, err := landlockRules(os.TempDir(), "/usr/bin", false)
	if err == nil {
		syscall.Close(rules)
	}
	return err == nil
}

// The calls no tool needs are refused by the filter, whoever makes them. Which
// of them would work outside depends on where the test runs.
func TestCallsAreFiltered(t *testing.T) {
	folders(t)
	for name, s := range layers(t) {
		for _, sockets := range []bool{false, true} {
			res, err := s.Run(t.Context(), hostile{sockets}, Job{Args: []string{"connect", "127.0.0.1:9", "/nowhere"}})
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				"io_uring failed: function not implemented", "setpgid failed: operation not permitted", "setsid failed: operation not permitted",
				"unshare failed: operation not permitted", "inet failed: operation not permitted", "inet6 failed: operation not permitted",
				"netlink failed: operation not permitted", "packet failed: operation not permitted",
			} {
				if !strings.Contains(string(res.Stdout), want) {
					t.Errorf("%s, sockets %t: no %q in\n%s", name, sockets, want, res.Stdout)
				}
			}
		}
	}
}

// Even for a process of the same user with no sandbox at all.
func TestAHardenedProcessHidesItsEnvironment(t *testing.T) {
	status, _ := os.ReadFile("/proc/self/status")
	var caps uint64
	if _, after, ok := strings.Cut(string(status), "CapEff:"); ok {
		fmt.Sscanf(strings.TrimSpace(after), "%x", &caps)
	}
	if caps&(1<<19) != 0 {
		t.Skip("CAP_SYS_PTRACE may look at any process")
	}
	open := fmt.Sprintf("/proc/%d/environ", theSecret(t, "sleep"))
	if data, err := os.ReadFile(open); !bytes.Contains(data, []byte("MARKER")) {
		t.Fatalf("control: %q, %v", data, err)
	}
	closed := fmt.Sprintf("/proc/%d/environ", theSecret(t, "hardened"))
	if data, err := os.ReadFile(closed); err == nil {
		t.Fatalf("read %q", data)
	}
}
