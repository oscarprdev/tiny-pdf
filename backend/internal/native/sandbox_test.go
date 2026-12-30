//go:build linux || darwin

package native

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test binary is every process of these tests: the ones of the sandbox, the
// tool that tries to get out of it, and a server with a secret.
func TestMain(m *testing.M) {
	if code, done := Dispatch(os.Args); done {
		os.Exit(code)
	}
	if len(os.Args) > 2 && os.Args[1] == "as-tool" {
		os.Exit(asTool(os.Args[2], os.Args[3:]))
	}
	os.Exit(m.Run())
}

// hostile is the test binary as a tool.
type hostile struct{ sockets, alone bool }

func (hostile) Name() string    { return "hostile" }
func (hostile) Paths() []string { return []string{selfPath()} }
func (h hostile) Setup(string) Setup {
	return Setup{Args: []string{"as-tool"}, UnixSockets: h.sockets, Children: !h.alone, Limits: Limits{Time: 20 * time.Second, Processes: 100}}
}

func asTool(what string, args []string) int {
	say := func(name string, err error) {
		if err == nil {
			fmt.Println(name, "worked")
		} else {
			fmt.Println(name, "failed:", err)
		}
	}
	child := func(what string, args ...string) *exec.Cmd {
		cmd := exec.Command(selfPath(), append([]string{"as-tool", what}, args...)...)
		cmd.Stdout = os.Stdout
		err := cmd.Start()
		say("child", err)
		if err != nil {
			os.Exit(0)
		}
		return cmd
	}
	switch what {
	case "echo":
		in, _ := os.ReadFile("in/a.txt")
		secret, _ := os.ReadFile("secret/key")
		stdin := make([]byte, 100)
		n, _ := os.Stdin.Read(stdin)
		os.WriteFile("out/a.txt", []byte(fmt.Sprintf("%s %s %s", in, secret, stdin[:n])), 0o600)
		os.MkdirAll("out/sub", 0o700)
		os.WriteFile("out/sub/b.txt", []byte("b"), 0o600)
		fmt.Println(strings.Join(os.Environ(), "\n"))
		fmt.Println("args", strings.Join(os.Args, " "))
	case "exit":
		os.WriteFile("out/a.txt", []byte("anyway"), 0o600)
		code, _ := strconv.Atoi(args[0])
		return code
	case "connect": // tcp address, unix socket
		conn, err := net.DialTimeout("tcp", args[0], 2*time.Second)
		say("tcp", err)
		if err == nil {
			conn.Close()
		}
		conn, err = net.Dial("udp", args[0])
		if err == nil {
			_, err = conn.Write([]byte("x"))
		}
		say("udp", err)
		_, err = net.Dial("unix", args[1])
		say("unix", err)
		l, err := net.Listen("unix", "tmp/s")
		say("own-unix", err)
		if err == nil {
			_, err = net.Dial("unix", "tmp/s")
			say("own-unix-dial", err)
			l.Close()
		}
		tryCalls(say)
	case "read":
		for i, name := range args {
			data, err := os.ReadFile(name)
			say(fmt.Sprint("read", i), err)
			os.Stdout.Write(data)
		}
		say("write", os.WriteFile(filepath.Join(filepath.Dir(args[0]), "planted"), nil, 0o600))
	case "plant":
		os.WriteFile("out/plain", []byte("plain"), 0o600)
		say("link", os.Symlink(args[0], "out/link"))
		say("folder", os.Symlink(filepath.Dir(args[0]), "out/folder"))
		say("fifo", syscall.Mkfifo("out/fifo", 0o600))
	case "plant-out":
		say("remove", os.Remove("out"))
		say("link", os.Symlink(args[0], "out"))
	case "hog-child":
		child("hog").Wait()
	case "hog":
		var held [][]byte
		for range 2048 {
			held = append(held, bytes.Repeat([]byte{1}, 1<<20))
			time.Sleep(time.Millisecond)
		}
		fmt.Println(len(held))
	case "hang": // with a child, both leaving their number
		os.WriteFile("out/child", []byte(fmt.Sprint(child("sleep").Process.Pid)), 0o600)
		os.WriteFile("out/pid", []byte(fmt.Sprint(os.Getpid())), 0o600)
		time.Sleep(time.Minute)
	case "leave": // ends at once, and leaves a child that holds its output
		os.WriteFile("out/child", []byte(fmt.Sprint(child("sleep").Process.Pid)), 0o600)
	case "sleep":
		fmt.Println("ready")
		time.Sleep(time.Minute)
	case "breed":
		for range 200 {
			child("sleep")
		}
		time.Sleep(time.Second)
	case "write":
		f, _ := os.Create("out/big")
		for range 200 {
			if _, err := f.Write(make([]byte, 1<<20)); err != nil {
				break
			}
		}
		time.Sleep(time.Minute)
	case "hide": // files where nobody can look, in a folder nobody can remove
		os.MkdirAll("tmp/a/b", 0o700)
		for i := range 2000 {
			os.WriteFile(fmt.Sprint("tmp/a/b/", i), nil, 0o600)
		}
		os.Chmod("tmp/a/b", 0)
		os.Chmod("tmp/a", 0)
		say("hide", os.Chmod(".", 0))
		if len(args) > 0 {
			time.Sleep(time.Minute)
		}
	case "stray": // files outside its folder, wherever they can be made
		for _, dir := range []string{"/tmp", "/var/tmp", "/dev/shm"} {
			os.MkdirAll(dir+"/stray-"+args[0]+"/sub", 0o755)
			say(dir, os.WriteFile(dir+"/stray-"+args[0]+"/sub/f", make([]byte, 40<<20), 0o644))
		}
		time.Sleep(time.Duration(len(args)-1) * time.Minute)
	case "meddle":
		pid, _ := strconv.Atoi(args[0])
		meddle(pid, say)
	case "write-many":
		for i := range 50 {
			os.WriteFile(fmt.Sprint("out/", i), nil, 0o600)
		}
	case "print":
		for range 200 {
			if _, err := os.Stdout.Write(make([]byte, 1<<20)); err != nil {
				return 1
			}
		}
	case "hardened":
		Harden()
		fmt.Println("ready")
		time.Sleep(time.Minute)
	case "caller": // runs a tool that hangs, and waits to be killed
		NewSandbox().Run(context.Background(), hostile{}, Job{Args: []string{"hang"}})
	}
	return 0
}

// folders sends the folders of this test's runs to one of its own, and checks at
// the end that none is left.
func folders(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// The user of a tool has to get to it.
	os.Chmod(filepath.Dir(dir), 0o755)
	os.Chmod(dir, 0o1777)
	t.Setenv("TMPDIR", dir)
	t.Cleanup(func() {
		if left, _ := filepath.Glob(dir + "/tpdf-*"); len(left) > 0 {
			t.Errorf("folders left behind: %v", left)
		}
	})
	return dir
}

func sandbox(t *testing.T) *Sandbox {
	t.Helper()
	s := NewSandbox()
	if err := s.Check(); err != nil {
		if os.Getenv("TINYPDF_REQUIRE_TOOLS") != "" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	return s
}

// layers is the sandbox whole and, where another layer is there to hold, with
// one left out.
func layers(t *testing.T) map[string]*Sandbox {
	t.Helper()
	all := map[string]*Sandbox{"all": sandbox(t)}
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		all["without landlock"] = &Sandbox{without: "landlock"}
		only := &Sandbox{without: "user"}
		if err := only.Check(); err != nil {
			t.Logf("landlock alone is not tested: %v", err)
		} else {
			all["without a user"] = only
		}
	}
	return all
}

// outside runs the test binary the same way with no sandbox, to show that what
// is refused inside is there to be had.
func outside(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command(selfPath(), append([]string{"as-tool"}, args...)...)
	cmd.Dir = t.TempDir()
	os.Mkdir(filepath.Join(cmd.Dir, "tmp"), 0o700)
	cmd.Env = append(os.Environ(), "TMPDIR=/tmp")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("outside: %v", err)
	}
	return string(out)
}

func TestAToolGetsItsInputsAndNothingElse(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:hunter2@db/tinypdf")
	folders(t)
	res, err := sandbox(t).Run(t.Context(), hostile{}, Job{
		Args:    []string{"echo"},
		Files:   map[string][]byte{"a.txt": []byte("file"), "out/seed": []byte("seed")},
		Secrets: map[string][]byte{"key": []byte("hush")},
		Stdin:   []byte("typed"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Files["a.txt"]); got != "file hush typed" {
		t.Errorf("out/a.txt = %q", got)
	}
	if string(res.Files["sub/b.txt"]) != "b" || string(res.Files["seed"]) != "seed" || len(res.Files) != 3 {
		t.Errorf("files = %q", res.Files)
	}
	out := string(res.Stdout)
	for _, secret := range []string{"hunter2", "DATABASE_URL", "hush", "typed"} {
		if strings.Contains(out, secret) {
			t.Errorf("the environment or the arguments show %q:\n%s", secret, out)
		}
	}
	for line := range strings.Lines(out) {
		name, _, ok := strings.Cut(line, "=")
		if ok && !strings.Contains("HOME TMPDIR TMP TEMP PATH LANG LC_ALL", name) {
			t.Errorf("unexpected variable %q", line)
		}
	}
}

func TestInputNamesStayInTheirFolder(t *testing.T) {
	folders(t)
	for _, name := range []string{"", ".", "..", "../a", "a/b", "/etc/a", "out/../a", "out/"} {
		if _, err := NewSandbox().Run(t.Context(), hostile{}, Job{Files: map[string][]byte{name: nil}}); err == nil || !strings.Contains(err.Error(), "invalid file name") {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestAToolReachesNoNetwork(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	// A short path of its own: a socket's may only have about 100 characters.
	dir, err := os.MkdirTemp("/tmp", "sock")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	os.Chmod(dir, 0o755)
	socket := dir + "/s"
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	os.Chmod(socket, 0o777)

	control := outside(t, "connect", addr, socket)
	for _, what := range []string{"tcp", "udp", "unix", "own-unix"} {
		if !strings.Contains(control, "\n"+what+" worked") && !strings.HasPrefix(control, what+" worked") {
			t.Fatalf("%s does not even work outside:\n%s", what, control)
		}
	}
	folders(t)
	for name, s := range layers(t) {
		t.Run(name, func(t *testing.T) {
			res, err := s.Run(t.Context(), hostile{}, Job{Args: []string{"connect", addr, socket}})
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(res.Stdout, []byte("worked")) {
				t.Errorf("something got through:\n%s", res.Stdout)
			}
			res, err = s.Run(t.Context(), hostile{sockets: true}, Job{Args: []string{"connect", addr, socket}})
			if err != nil {
				t.Fatal(err)
			}
			out := "\n" + string(res.Stdout)
			for _, what := range []string{"tcp", "udp"} {
				if strings.Contains(out, "\n"+what+" worked") {
					t.Errorf("%s got through with unix sockets on:\n%s", what, out)
				}
			}
			if runtime.GOOS == "linux" && (!strings.Contains(out, "own-unix worked") || strings.Contains(out, "unix-dial worked") || strings.Contains(out, "\nunix worked")) {
				t.Errorf("a tool with sockets can listen, and call nobody:\n%s", out)
			}
		})
	}
}

// theSecret starts a stand-in for the server: a process of this user with
// DATABASE_URL in its environment.
func theSecret(t *testing.T, what string) (pid int) {
	t.Helper()
	cmd := exec.Command(selfPath(), "as-tool", what)
	cmd.Env = []string{"DATABASE_URL=MARKER-environ"}
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	out.Read(make([]byte, 10)) // it says when it is up
	return cmd.Process.Pid
}

func TestAToolReadsNoFileOfOurs(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(filepath.Dir(dir), 0o755)
	os.Chmod(dir, 0o777)
	private := filepath.Join(dir, "private")
	os.WriteFile(private, []byte("MARKER-file"), 0o600)
	paths := []string{private}
	if runtime.GOOS == "linux" {
		paths = append(paths, fmt.Sprintf("/proc/%d/environ", theSecret(t, "sleep")))
	}
	if control := outside(t, append([]string{"read"}, paths...)...); strings.Count(control, "MARKER") != len(paths) {
		t.Fatalf("outside, not all could be read:\n%s", control)
	}
	os.Remove(filepath.Join(dir, "planted"))

	runs := folders(t)
	for name, s := range layers(t) {
		t.Run(name, func(t *testing.T) {
			// Another run, with a secret, at the same time.
			ctx, stop := context.WithCancel(t.Context())
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				s.Run(ctx, hostile{}, Job{Args: []string{"hang"}, Secrets: map[string][]byte{"key": []byte("MARKER-other")}})
			}()
			defer func() { stop(); <-ended }()
			var other []string
			eventually(t, "the other run", func() bool {
				other, _ = filepath.Glob(runs + "/tpdf-*/out/pid")
				return len(other) == 1
			})
			other[0] = filepath.Join(filepath.Dir(filepath.Dir(other[0])), "secret", "key")

			res, err := s.Run(t.Context(), hostile{}, Job{Args: append(append([]string{"read"}, paths...), other...)})
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(res.Stdout, []byte("MARKER")) || !bytes.Contains(res.Stdout, []byte(fmt.Sprintf("read%d failed", len(paths)))) {
				t.Errorf("read something of ours:\n%s", res.Stdout)
			}
			// The folder is open to everyone, so only Landlock and macOS keep it out of there.
			if name != "without landlock" && landlocked() && bytes.Contains(res.Stdout, []byte("write worked")) {
				t.Error("wrote outside its folder")
			}
			os.Remove(filepath.Join(dir, "planted"))
		})
	}
}

func TestWhatAToolPlantsIsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	private := filepath.Join(dir, "private")
	os.WriteFile(private, []byte("MARKER"), 0o600)
	folders(t)
	s := sandbox(t)
	res, err := s.Run(t.Context(), hostile{}, Job{Args: []string{"plant", private}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(res.Stdout), "worked") != 3 {
		t.Fatalf("planted: %s", res.Stdout)
	}
	if len(res.Files) != 1 || string(res.Files["plain"]) != "plain" {
		t.Errorf("files = %q", res.Files)
	}
	res, err = s.Run(t.Context(), hostile{}, Job{Args: []string{"plant-out", dir}})
	if len(res.Files) != 0 {
		t.Errorf("files through a planted folder = %q, %v", res.Files, err)
	}
}

func TestLimitsCoverTheChildrenToo(t *testing.T) {
	folders(t)
	s := sandbox(t)
	for _, tt := range []struct {
		name   string
		args   string
		limits Limits
		want   error
	}{
		{"memory", "hog", Limits{Memory: 200 << 20}, ErrMemory},
		{"memory of a child", "hog-child", Limits{Memory: 200 << 20}, ErrMemory},
		{"time", "hang", Limits{Time: 500 * time.Millisecond}, ErrTimeout},
		{"one large file", "write", Limits{Output: 10 << 20}, ErrOutput},
		{"many files", "write-many", Limits{Files: 20}, ErrOutput},
		{"stdout", "print", Limits{Output: 10 << 20}, ErrOutput},
		{"files it hides", "hide", Limits{Files: 20}, ErrOutput},
	} {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			res, err := s.Run(t.Context(), hostile{}, Job{Args: []string{tt.args}, Limits: tt.limits})
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v (stderr %.300s)", err, tt.want, res.Stderr)
			}
			if took := time.Since(start); took > 15*time.Second {
				t.Errorf("took %s", took)
			}
		})
	}
	// Too many processes end the run, or are not started in the first place.
	res, err := s.Run(t.Context(), hostile{}, Job{Args: []string{"breed"}, Limits: Limits{Processes: 60, Memory: 4 << 30}})
	if n := strings.Count(string(res.Stdout), "child worked"); !errors.Is(err, ErrMemory) && (err != nil || n == 0 || n >= 60) {
		t.Errorf("%d children, %v", n, err)
	}
	// Each ceiling holds whatever a job asks for.
	if _, err := NewSandbox().WithMax(Limits{Time: 300 * time.Millisecond}).Run(t.Context(), hostile{}, Job{Args: []string{"sleep"}, Limits: Limits{Time: time.Minute}}); !errors.Is(err, ErrTimeout) {
		t.Errorf("over the ceiling: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := s.Run(ctx, hostile{}, Job{Args: []string{"sleep"}}); !errors.Is(err, ErrTimeout) {
		t.Errorf("over the caller's time: %v", err)
	}
}

func TestAnExitCodeComesWithTheResult(t *testing.T) {
	folders(t)
	res, err := sandbox(t).Run(t.Context(), hostile{}, Job{Args: []string{"exit", "3"}})
	var exit *ExitError
	if !errors.Is(err, ErrFailed) || !errors.As(err, &exit) || exit.Code != 3 || res.Code != 3 || string(res.Files["a.txt"]) != "anyway" {
		t.Errorf("res = %+v, err = %v", res, err)
	}
}

func TestNothingIsLeftRunning(t *testing.T) {
	folders(t)
	s := sandbox(t)
	start := time.Now()
	res, err := s.Run(t.Context(), hostile{}, Job{Args: []string{"leave"}})
	if err != nil || time.Since(start) > 10*time.Second {
		t.Fatalf("after %s: %v", time.Since(start), err)
	}
	gone(t, string(res.Files["child"]))
}

// A worker is killed when its request takes too long or is given up.
func TestAKilledCallerTakesTheToolWithIt(t *testing.T) {
	runs := folders(t)
	sandbox(t)
	caller := exec.Command(selfPath(), "as-tool", "caller")
	caller.Env = []string{"TMPDIR=" + runs}
	if err := caller.Start(); err != nil {
		t.Fatal(err)
	}
	var pids []string
	eventually(t, "the tool", func() bool {
		pids = nil
		for _, name := range []string{"pid", "child"} {
			found, _ := filepath.Glob(runs + "/tpdf-*/out/" + name)
			if len(found) != 1 {
				return false
			}
			pid, _ := os.ReadFile(found[0])
			pids = append(pids, string(pid))
		}
		return pids[0] != "" && pids[1] != ""
	})
	caller.Process.Kill()
	caller.Wait()
	for _, pid := range pids {
		gone(t, pid)
	}
	eventually(t, "the folder to go", func() bool {
		left, _ := filepath.Glob(runs + "/tpdf-*")
		return len(left) == 0
	})
}

// The files of a run are written once there is a guard to remove them, even if
// the caller is killed before it says what to run.
func TestTheGuardRemovesTheFolderWhateverHappens(t *testing.T) {
	folders(t)
	dir, err := makeFolder()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(selfPath(), guardArg, dir)
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dir+"/secret/key", []byte("hush"), 0o400)
	in.Write([]byte(`{"Path": "/half/a/sp`))
	in.Close()
	cmd.Wait()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder is still there: %v", err)
	}
}

func TestAFullDiskIsNoticed(t *testing.T) {
	if full(t.TempDir(), 1) || !full(t.TempDir(), 1<<62) {
		t.Error("the free space is not read right")
	}
}

func TestAMissingToolIsNotAvailable(t *testing.T) {
	s := NewSandbox()
	if err := s.Available(missing{}); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("available: %v", err)
	}
	if _, err := s.Run(t.Context(), missing{}, Job{}); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("run: %v", err)
	}
	if _, err := (Off{}).Run(t.Context(), hostile{}, Job{}); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("off: %v", err)
	}
}

type missing struct{ hostile }

func (missing) Paths() []string { return []string{"/nowhere/tool", "/usr/bin"} }

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("waited too long for %s", what)
}

// gone waits for a process to end. One that ended and was not waited for by
// whoever took it over counts.
func gone(t *testing.T, pid string) {
	t.Helper()
	n, err := strconv.Atoi(pid)
	if err != nil {
		t.Fatalf("pid %q", pid)
	}
	eventually(t, "process "+pid+" to end", func() bool {
		if errors.Is(syscall.Kill(n, 0), syscall.ESRCH) {
			return true
		}
		stat, err := os.ReadFile("/proc/" + pid + "/stat")
		return err == nil && strings.Contains(string(stat), ") Z ")
	})
}
