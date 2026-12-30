package native

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	try("datagram", syscall.SYS_SOCKET, syscall.AF_UNIX, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	pair := func(kind uintptr) error {
		var fds [2]int32
		_, _, errno := syscall.RawSyscall6(syscall.SYS_SOCKETPAIR, syscall.AF_UNIX, kind, 0, uintptr(unsafe.Pointer(&fds)), 0, 0)
		if errno != 0 {
			return errno
		}
		return nil
	}
	say("datagram-pair", pair(syscall.SOCK_DGRAM))
	try("shmget", syscall.SYS_SHMGET, 0, 4096, 0o600)
	try("msgget", syscall.SYS_MSGGET, 0, 0o600, 0)
	try("semget", syscall.SYS_SEMGET, 0, 1, 0o600)
	try("mq_open", syscall.SYS_MQ_OPEN, uintptr(unsafe.Pointer(&params[0])), syscall.O_CREAT, 0o600)
	try("memfd", sysMemfdCreate, uintptr(unsafe.Pointer(&params[0])), 0, 0)
	parent := uintptr(os.Getppid())
	try("kill", syscall.SYS_KILL, parent, 0, 0)
	try("tgkill", syscall.SYS_TGKILL, parent, parent, 0)
	try("tkill", syscall.SYS_TKILL, parent, 0, 0)
	try("sigqueue", syscall.SYS_RT_SIGQUEUEINFO, parent, 0, uintptr(unsafe.Pointer(&params[0])))
	try("pidfd-signal", sysPidfdSignal, 0, 0, 0)
	try("prlimit", sysPrlimit64, parent, syscall.RLIMIT_NOFILE, 0)

	// What it may do, said in other words so the rest can be looked for.
	fine := func(name string, err error) {
		if err == nil {
			fmt.Println(name, "is fine")
		} else {
			fmt.Println(name, "failed:", err)
		}
	}
	self := os.Getpid()
	fine("stream-pair", pair(syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC))
	fine("own-kill", syscall.Kill(self, 0))
	fine("group-kill", syscall.Kill(0, 0))
	fine("own-tgkill", func() error {
		if _, _, errno := syscall.RawSyscall(syscall.SYS_TGKILL, uintptr(self), uintptr(syscall.Gettid()), 0); errno != 0 {
			return errno
		}
		return nil
	}())
	var now syscall.Rlimit
	fine("own-prlimit", syscall.Getrlimit(syscall.RLIMIT_NOFILE, &now))
}

func meddle(int, func(string, error)) {} // see tryCalls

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
			res, err := s.Run(t.Context(), hostile{sockets: sockets}, Job{Args: []string{"connect", "127.0.0.1:9", "/nowhere"}})
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				"io_uring failed: function not implemented", "setpgid failed: operation not permitted", "setsid failed: operation not permitted",
				"unshare failed: operation not permitted", "inet failed: operation not permitted", "inet6 failed: operation not permitted",
				"netlink failed: operation not permitted", "packet failed: operation not permitted",
				"datagram failed: operation not permitted", "datagram-pair failed: operation not permitted",
				"shmget failed: operation not permitted", "msgget failed: operation not permitted", "semget failed: operation not permitted",
				"mq_open failed: operation not permitted", "memfd failed: function not implemented",
				"\nkill failed: operation not permitted", "\ntgkill failed: operation not permitted", "tkill failed: operation not permitted",
				"sigqueue failed: operation not permitted", "pidfd-signal failed: operation not permitted", "\nprlimit failed: operation not permitted",
				"stream-pair is fine", "own-kill is fine", "group-kill is fine", "own-tgkill is fine", "own-prlimit is fine",
			} {
				if !strings.Contains(string(res.Stdout), want) {
					t.Errorf("%s, sockets %t: no %q in\n%s", name, sockets, want, res.Stdout)
				}
			}
		}
	}
}

// Without Landlock a tool can write to the folders that are open to everyone.
// What it leaves there counts, and goes with it.
func TestNothingStaysInTheOpenFolders(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("only a tool with a user of its own runs without Landlock")
	}
	folders(t)
	sandbox(t)
	s := &Sandbox{without: withoutLandlock}
	left := func() []string {
		var all []string
		for _, dir := range []string{"/tmp", "/var/tmp", "/dev/shm"} {
			found, _ := filepath.Glob(dir + "/stray-*")
			all = append(all, found...)
		}
		return all
	}
	res, err := s.Run(t.Context(), hostile{}, Job{Args: []string{"stray", "a"}})
	if err != nil || !bytes.Contains(res.Stdout, []byte("/tmp worked")) {
		t.Fatalf("nothing was written: %v\n%s", err, res.Stdout)
	}
	if found := left(); len(found) > 0 {
		t.Errorf("left behind: %q", found)
	}
	// /tmp and /var/tmp hold 80 MB by now, and it stays around.
	_, err = s.Run(t.Context(), hostile{}, Job{Args: []string{"stray", "b", "stay"}, Limits: Limits{Output: 1 << 20}})
	if !errors.Is(err, ErrOutput) || len(left()) > 0 {
		t.Errorf("err = %v, left %q", err, left())
	}
}

func TestInstallFolder(t *testing.T) {
	for program, want := range map[string]string{
		"/usr/bin/qpdf": "/usr/bin", "/opt/libreoffice/program/oosplash": "/opt/libreoffice", "/opt/tool": "/opt/tool",
	} {
		if got := installFolder(program); got != want {
			t.Errorf("%s = %s, want %s", program, got, want)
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
