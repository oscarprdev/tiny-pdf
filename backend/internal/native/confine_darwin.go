package native

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// On a Mac the app runs for the person it belongs to, so there is no other user
// to become. sandbox-exec, which comes with macOS, closes the network, hides the
// home folders and keeps the tool away from the other processes. It holds less
// than what Linux has: a tool that starts others could let one leave its group.

const sandboxExec = "/usr/bin/sandbox-exec"

func become(sp spec) error {
	if err := os.Chdir(sp.Dir); err != nil {
		return err
	}
	if err := limitProcess(sp.Limits); err != nil {
		return err
	}
	program, err := filepath.EvalSymlinks(sp.Path)
	if err != nil {
		return err
	}
	args := append([]string{sandboxExec, "-p", profile(sp, filepath.Dir(program)), sp.Path}, sp.Args...)
	return fmt.Errorf("%s: %w", sandboxExec, syscall.Exec(sandboxExec, args, sp.Env))
}

// profile is what sandbox-exec allows. The last rule that matches wins.
func profile(sp spec, programDir string) string {
	quote := func(s string) string { return strconv.Quote(s) }
	rules := []string{
		`(version 1)`,
		`(allow default)`,
		`(deny network*)`,
		// Other processes: their environment, signals, and asking the system to
		// start something that is not shut in.
		`(deny signal)`,
		`(allow signal (target self))`,
		`(deny process-info*)`,
		`(allow process-info* (target self))`,
		`(deny sysctl-read (sysctl-name-prefix "kern.procargs"))`,
		`(deny lsopen)`,
		`(deny appleevent-send)`,
		`(deny job-creation)`,
		`(deny mach-lookup)`,
		`(deny file-read-data (subpath "/Users") (subpath "/Volumes") (subpath "/private/tmp") (subpath "/private/var/folders") (subpath "/private/var/tmp"))`,
		`(deny file-write*)`,
		`(allow file-write* (literal "/dev/null") (literal "/dev/zero") (literal "/dev/dtracehelper"))`,
		`(allow file-read-data (subpath ` + quote(programDir) + `))`,
		`(allow file-read-data file-write* (subpath ` + quote(sp.Dir) + `))`,
	}
	if !sp.Children {
		rules = append(rules, `(deny process-fork)`)
	}
	if sp.UnixSockets {
		rules = append(rules,
			// Listening, and calling nobody. LibreOffice first asks whether it could
			// write to /tmp.
			`(allow network-bind network-inbound (regex #"^/private/tmp/OSL_PIPE_"))`,
			`(allow file-write* (literal "/private/tmp") (regex #"^/private/tmp/OSL_PIPE_"))`)
	}
	if sp.Children {
		// The one service LibreOffice can't start without: an application of macOS
		// says there that it runs. Opening others through it is denied above.
		rules = append(rules, `(allow mach-lookup (global-name "com.apple.coreservices.launchservicesd"))`)
	}
	return strings.Join(rules, "\n")
}

func isDenied(err error) bool { return errors.Is(err, syscall.EPERM) }

// Harden does nothing here: a process can't be hidden from its own user.
func Harden() {}

// adoptOrphans is not possible on a Mac, where launchd takes them.
func adoptOrphans() {}

func waitFor(pid int) int { return pid }

func userOf(int, string) int { return os.Geteuid() }

func ownUser(int) int { return os.Geteuid() }

// openPlaces is empty, as the profile lets nothing be written outside.
func openPlaces(string) []string { return nil }

var lastUsage struct {
	at        time.Time
	memory    int64
	processes int
}

// usage is the memory and the number of processes of a group. It takes a run of
// ps, so it looks only a few times a second.
func usage(group int) (memory int64, processes int) {
	if time.Since(lastUsage.at) < 300*time.Millisecond {
		return lastUsage.memory, lastUsage.processes
	}
	out, err := exec.Command("/bin/ps", "-axo", "pid=,pgid=,rss=").Output()
	if err != nil {
		return lastUsage.memory, lastUsage.processes
	}
	for line := range bytes.Lines(out) {
		f := strings.Fields(string(line))
		if len(f) == 3 && (f[0] == strconv.Itoa(group) || f[1] == strconv.Itoa(group)) {
			kb, _ := strconv.ParseInt(f[2], 10, 64)
			memory += kb << 10
			processes++
		}
	}
	lastUsage.at, lastUsage.memory, lastUsage.processes = time.Now(), memory, processes
	return memory, processes
}
