// Package native runs the programs that do what Go's standard library can't:
// LibreOffice, Tesseract, Poppler, qpdf and the NSS tools. What they are given
// comes from anyone, so each run happens in a folder of its own, with limits,
// no network, no environment and no view of the server's files.
//
// Each program is one type that implements Tool. A Runner runs them: Sandbox
// for real, Off when nothing may run. Whoever needs one gets it handed in.
package native

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Tool is a program that can be run.
type Tool interface {
	Name() string           // what to call it: "qpdf"
	Paths() []string        // where it may be installed, best first; PATH is never read
	Setup(dir string) Setup // what every run of it gets, for a run in the folder dir
}

// Setup is the part of a run that no caller can change.
type Setup struct {
	Args        []string          // come before those of the job
	Env         []string          // added to the little every tool gets
	Files       map[string][]byte // written into the folder first, by path in it
	UnixSockets bool              // it has to be able to listen on a socket in /tmp; there is never a network
	Children    bool              // it starts other programs, which only macOS asks about
	Limits      Limits            // when a job asks for none
}

// Job is one run of a tool. It works in an empty folder of its own, which is
// also its current folder, so paths in Args are relative to it:
//
//	in/      the Files, by name; "out/name" puts one in out/ instead
//	secret/  the Secrets, by name
//	out/     what the tool writes here comes back in Result.Files
//
// Passwords and keys go in Secrets or Stdin and NEVER in Args: the arguments of
// a process can be read by others and end up in logs. Args are not read by a
// shell, but a tool reads what starts with "-" as an option, so nothing a
// person typed goes in Args before it is checked.
type Job struct {
	Args    []string
	Files   map[string][]byte
	Secrets map[string][]byte
	Stdin   []byte
	Limits  Limits
}

// Limits is what one run may use, the program and everything it starts
// together. Zero means what is usual for the tool, never “no limit”.
type Limits struct {
	Time      time.Duration
	Memory    int64 // bytes
	Output    int64 // bytes written to out/, and to stdout
	Files     int   // files in out/
	Processes int   // processes, and on Linux threads
}

// usual is what a tool gets when nothing says otherwise.
var usual = Limits{Time: time.Minute, Memory: 512 << 20, Output: 100 << 20, Files: 500, Processes: 32}

// or fills what l leaves at zero from other.
func (l Limits) or(other Limits) Limits {
	fill(&l.Time, other.Time)
	fill(&l.Memory, other.Memory)
	fill(&l.Output, other.Output)
	fill(&l.Files, other.Files)
	fill(&l.Processes, other.Processes)
	return l
}

// within lowers l to max, where max says something.
func (l Limits) within(max Limits) Limits {
	lower(&l.Time, max.Time)
	lower(&l.Memory, max.Memory)
	lower(&l.Output, max.Output)
	lower(&l.Files, max.Files)
	lower(&l.Processes, max.Processes)
	return l
}

type number interface{ ~int | ~int64 }

func fill[T number](v *T, other T) {
	if *v <= 0 {
		*v = other
	}
}

func lower[T number](v *T, max T) {
	if max > 0 && *v > max {
		*v = max
	}
}

// Result is what a run left behind. All of it was written by a program that
// read an untrusted file, so it is untrusted too.
type Result struct {
	Files  map[string][]byte // what is in out/, by path in it
	Stdout []byte
	Stderr []byte // the first of it. It can quote the file: don't log it
	Code   int    // the exit code
}

// Why a run gave no result.
var (
	ErrNotAvailable = errors.New("native: not available")
	ErrTimeout      = errors.New("native: took too long")
	ErrMemory       = errors.New("native: used too much memory")
	ErrOutput       = errors.New("native: wrote too much")
	ErrFailed       = errors.New("native: failed")
)

// ExitError is an ErrFailed that says how the tool ended. The Result comes with
// it, as some tools also exit with a code for a mere warning (3 for qpdf).
type ExitError struct {
	Tool string
	Code int // -1 when a signal ended it
}

func (e *ExitError) Error() string { return fmt.Sprintf("native: %s exited with %d", e.Tool, e.Code) }
func (e *ExitError) Unwrap() error { return ErrFailed }

// Runner runs tools.
type Runner interface {
	// Available says whether the tool can be run here: nil, or an
	// ErrNotAvailable with the reason.
	Available(t Tool) error
	// Run runs it once and waits. The folder is gone when it returns.
	Run(ctx context.Context, t Tool, job Job) (Result, error)
}

// Off runs nothing.
type Off struct{}

func (Off) Available(t Tool) error {
	return fmt.Errorf("%w: no tools are run here", ErrNotAvailable)
}

func (o Off) Run(_ context.Context, t Tool, _ Job) (Result, error) { return Result{}, o.Available(t) }

// inBin is where a program called name is installed, on Debian, by hand and by
// Homebrew.
func inBin(name string) []string {
	return []string{"/usr/bin/" + name, "/usr/local/bin/" + name, "/opt/homebrew/bin/" + name}
}
