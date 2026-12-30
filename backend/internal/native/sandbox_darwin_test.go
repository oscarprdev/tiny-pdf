package native

import (
	"bytes"
	"fmt"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func tryCalls(func(string, error)) {}

func landlocked() bool { return true }

// meddle tries to reach another process of this user.
func meddle(pid int, say func(string, error)) {
	say("kill", syscall.Kill(pid, 0))
	name := []int32{1, 49, int32(pid)} // CTL_KERN, KERN_PROCARGS2: its arguments and environment
	data := make([]byte, 1<<20)
	size := uintptr(len(data))
	_, _, errno := syscall.Syscall6(syscall.SYS___SYSCTL, uintptr(unsafe.Pointer(&name[0])), 3, uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)), 0, 0)
	if errno == 0 && bytes.Contains(data[:size], []byte("MARKER")) {
		fmt.Println("environment worked")
	} else {
		fmt.Println("environment failed:", errno)
	}
}

func TestAToolMeddlesWithNoProcess(t *testing.T) {
	pid := fmt.Sprint(theSecret(t, "sleep"))
	if control := outside(t, "meddle", pid); strings.Count(control, "worked") != 2 {
		t.Fatalf("outside:\n%s", control)
	}
	folders(t)
	res, err := sandbox(t).Run(t.Context(), hostile{}, Job{Args: []string{"meddle", pid}})
	if err != nil || bytes.Contains(res.Stdout, []byte("worked")) {
		t.Errorf("%v\n%s", err, res.Stdout)
	}
	res, err = sandbox(t).Run(t.Context(), hostile{alone: true}, Job{Args: []string{"leave"}})
	if err != nil || !bytes.Contains(res.Stdout, []byte("child failed")) {
		t.Errorf("a tool that starts nothing started something: %v\n%s", err, res.Stdout)
	}
}

func TestWhatAProfileOpens(t *testing.T) {
	const service = `(allow mach-lookup (global-name "com.apple.coreservices.launchservicesd"))`
	alone := profile(spec{Dir: "/run/one"}, "/bin")
	if strings.Contains(alone, "allow mach-lookup") || strings.Contains(alone, "allow network") || !strings.Contains(alone, "(deny process-fork)") {
		t.Errorf("a tool that starts nothing:\n%s", alone)
	}
	office := profile(spec{Dir: "/run/one", Children: true, UnixSockets: true}, "/bin")
	if strings.Count(office, "allow mach-lookup") != 1 || !strings.Contains(office, service) {
		t.Errorf("the services of a tool that starts others:\n%s", office)
	}
	if strings.Contains(office, "network-outbound") || strings.Contains(office, "(allow network*") {
		t.Errorf("a tool that listens may call others:\n%s", office)
	}
}
