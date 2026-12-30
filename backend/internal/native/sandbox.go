package native

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Sandbox runs each tool in a chain of processes, all of them this binary:
//
//	the caller → tool-guard → tool-exec, which turns into the tool
//
// tool-exec gives up every right the tool must not have (exec.go and the
// confine files) and becomes it. tool-guard (guard.go) stays outside, watches
// what the tool and its children use, and kills them all when it is over, even
// if the caller is killed first.
type Sandbox struct {
	max     Limits
	without string // a layer of confine_linux.go to leave out, for the tests that prove the others
}

// The arguments that start this binary as one of those processes.
const (
	guardArg = "tool-guard"
	execArg  = "tool-exec"
	probeArg = "tool-probe"
)

// Dispatch does the work of those processes. Every program that runs tools
// calls it first, before it reads any settings, and exits with code when done.
func Dispatch(args []string) (code int, done bool) {
	if len(args) < 2 {
		return 0, false
	}
	switch args[1] {
	case guardArg:
		return guard(args), true
	case execArg:
		return toolExec(args), true
	case probeArg:
		return probe(), true
	}
	return 0, false
}

// NewSandbox runs tools with their usual limits.
func NewSandbox() *Sandbox { return &Sandbox{} }

// WithMax lowers the limits of every run to max, where max says something.
func (s *Sandbox) WithMax(max Limits) *Sandbox {
	s.max = max
	return s
}

// Check says whether tools can be shut in on this computer, by trying with this
// binary. When they can't, use Off: a run would fail for the same reason.
func (s *Sandbox) Check() error {
	_, err := s.Run(context.Background(), prober{}, Job{Args: []string{probeArg}, Limits: Limits{Time: 10 * time.Second}})
	if errors.Is(err, ErrFailed) {
		return fmt.Errorf("%w: the network could not be closed off", ErrNotAvailable)
	}
	return err
}

// prober is this binary, run as a tool.
type prober struct{}

func (prober) Name() string       { return "probe" }
func (prober) Paths() []string    { return []string{selfPath()} }
func (prober) Setup(string) Setup { return Setup{} }

// selfPath is this binary. On Linux it is a path that also works for a user who
// can't reach the folder the binary is in.
func selfPath() string {
	if runtime.GOOS == "linux" {
		return "/proc/self/exe"
	}
	self, _ := os.Executable()
	return self
}

// Available says whether t is installed.
func (s *Sandbox) Available(t Tool) error {
	_, err := find(t)
	return err
}

func find(t Tool) (string, error) {
	for _, p := range t.Paths() {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: %s is not installed", ErrNotAvailable, t.Name())
}

// spec is what the guard is told to run.
type spec struct {
	Dir         string `json:"-"` // an argument, as the guard has to know it before it has a spec
	Path        string
	Args, Env   []string
	Stdin       []byte `json:",omitempty"` // never in what tool-exec gets as an argument
	UnixSockets bool
	Children    bool
	Limits      Limits
	Without     string `json:",omitempty"`
}

// status is how it went.
type status struct {
	Why    why
	Detail string
	Code   int
}

type why int

const (
	exited     why = iota + 1 // on its own, with Code
	notStarted                // Detail says what could not be set up
	overTime
	overMemory
	overOutput
	abandoned // the caller is gone
)

const maxStderr = 64 << 10

func (s *Sandbox) Run(ctx context.Context, t Tool, job Job) (Result, error) {
	var res Result
	program, err := find(t)
	if err != nil {
		return res, err
	}
	self, err := os.Executable()
	if err != nil {
		return res, err
	}
	dir, err := makeFolder()
	if err != nil {
		return res, err
	}
	defer removeFolder(dir)

	setup := t.Setup(dir)
	limits := job.Limits.or(setup.Limits).or(usual).within(s.max)
	if end, ok := ctx.Deadline(); ok {
		limits.Time = min(limits.Time, time.Until(end))
	}
	if limits.Time <= 0 || ctx.Err() != nil {
		return res, ErrTimeout
	}
	line, err := json.Marshal(spec{
		Path: program, Args: append(append([]string{}, setup.Args...), job.Args...), Env: append(environment(dir), setup.Env...),
		Stdin: job.Stdin, UnixSockets: setup.UnixSockets, Children: setup.Children, Limits: limits, Without: s.without,
	})
	if err != nil {
		return res, err
	}

	report, reportW, err := os.Pipe()
	if err != nil {
		return res, err
	}
	defer report.Close()
	stdout, stderr := &head{limit: int(limits.Output), strict: true}, &head{limit: maxStderr}
	cmd := exec.Command(self, guardArg, dir)
	cmd.Env = []string{} // empty, as nil would pass this process's own on
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.ExtraFiles = []*os.File{reportW} // file 3
	cmd.WaitDelay = 5 * time.Second
	// The guard lives as long as this stays open: when this process is killed,
	// the system closes it.
	lifeline, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	reportW.Close()
	if err != nil {
		return res, fmt.Errorf("native: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { lifeline.Close() })
	defer stop()
	// The files go in once the guard is there, which removes them even if this
	// process is killed halfway.
	if err := writeInputs(dir, setup, job); err != nil {
		lifeline.Close()
		cmd.Wait()
		return res, err
	}
	lifeline.Write(append(line, '\n')) // an error shows as a missing report
	var st status
	reported := json.NewDecoder(io.LimitReader(report, 64<<10)).Decode(&st)
	var unread error
	if reported == nil && st.Why == exited {
		res.Files, unread = collect(dir, limits)
	}
	// Now the guard may go, and take the folder with it.
	lifeline.Close()
	cmd.Wait()

	switch {
	case ctx.Err() != nil || st.Why == overTime:
		return Result{}, ErrTimeout
	case reported != nil:
		return Result{}, fmt.Errorf("%w: the guard was lost", ErrFailed)
	case st.Why == notStarted:
		return Result{}, fmt.Errorf("%w: %s", ErrNotAvailable, st.Detail)
	case st.Why == overMemory:
		return Result{}, ErrMemory
	case st.Why == overOutput || stdout.over:
		return Result{}, ErrOutput
	case unread != nil:
		return Result{}, unread
	}
	res.Stdout, res.Stderr, res.Code = stdout.buf.Bytes(), stderr.buf.Bytes(), st.Code
	if st.Code != 0 {
		return res, &ExitError{t.Name(), st.Code}
	}
	return res, nil
}

// environment is all a tool knows of the world around it.
func environment(dir string) []string {
	return []string{
		"HOME=" + dir + "/home", "TMPDIR=" + dir + "/tmp", "TMP=" + dir + "/tmp", "TEMP=" + dir + "/tmp",
		"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "LC_ALL=C.UTF-8",
	}
}

// makeFolder makes the folder of one run, with nothing in it yet.
func makeFolder() (string, error) {
	dir, err := os.MkdirTemp("", "tpdf-")
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(dir) // what is allowed is decided by real paths
	for _, sub := range []string{"in", "out", "secret", "home", "tmp"} {
		if err == nil {
			err = os.Mkdir(filepath.Join(real, sub), 0o700)
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return real, nil
}

func writeInputs(dir string, setup Setup, job Job) error {
	for name, data := range setup.Files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			return err
		}
	}
	for name, data := range job.Files {
		in := "in"
		if rest, ok := strings.CutPrefix(name, "out/"); ok {
			in, name = "out", rest
		}
		if err := writeInput(filepath.Join(dir, in), name, data, 0o600); err != nil {
			return err
		}
	}
	for name, data := range job.Secrets {
		if err := writeInput(filepath.Join(dir, "secret"), name, data, 0o400); err != nil {
			return err
		}
	}
	return nil
}

func writeInput(dir, name string, data []byte, mode fs.FileMode) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("native: invalid file name %q", name)
	}
	return os.WriteFile(filepath.Join(dir, name), data, mode)
}

// collect reads out/. The tool may have left anything there, such as a link to a
// file it could not read itself: only plain files are read, and never one
// outside the folder.
func collect(dir string, limits Limits) (map[string][]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files := map[string][]byte{}
	left := limits.Output
	err = fs.WalkDir(root.FS(), "out", func(name string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, left+1))
		if err != nil {
			return err
		}
		if left -= int64(len(data)); left < 0 || len(files) >= limits.Files {
			return ErrOutput
		}
		files[strings.TrimPrefix(path.Clean(name), "out/")] = data
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrOutput) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: its files could not be read", ErrFailed)
	}
	return files, nil
}

// head keeps the first bytes written to it. When strict, more than that is an
// error, which closes the pipe the tool writes to.
type head struct {
	buf    bytes.Buffer
	limit  int
	strict bool
	over   bool
}

func (h *head) Write(p []byte) (int, error) {
	room := h.limit - h.buf.Len()
	if len(p) <= room {
		return h.buf.Write(p)
	}
	h.over = true
	h.buf.Write(p[:room])
	if h.strict {
		return room, ErrOutput
	}
	return len(p), nil
}
