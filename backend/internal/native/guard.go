//go:build linux || darwin

package native

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

const (
	watchEvery = 50 * time.Millisecond
	// What the folder may hold besides the output: temporary files, a profile.
	scratchBytes = 64 << 20
	scratchFiles = 1000
)

// guard is the whole life of a tool-guard process: it reads a spec from its
// input, runs the tool, and says how it went on file 3. It leaves nothing
// behind, whatever happens to the tool or to the process that asked.
func guard() int {
	Harden()
	adoptOrphans()
	// A Ctrl+C in the terminal reaches this process too, and must not end it
	// before the tool. Being caught, not ignored, the tool doesn't inherit it.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)

	syscall.CloseOnExec(3)
	report := os.NewFile(3, "report")
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadBytes('\n')
	var sp spec
	if err != nil || json.Unmarshal(line, &sp) != nil {
		return 1
	}
	gone := make(chan struct{})
	go func() {
		io.Copy(io.Discard, in) // nothing more is sent: it ends when the caller does
		close(gone)
	}()

	defer os.RemoveAll(sp.Dir)
	json.NewEncoder(report).Encode(watch(sp, gone))
	<-gone // the caller has read the results, or was killed
	return 0
}

// watch runs the tool and waits until it and everything it started is gone.
func watch(sp spec, gone <-chan struct{}) status {
	size, files := folder(sp.Dir)
	pid, failed, err := launch(sp)
	if err != nil {
		return status{Why: notStarted, Detail: err.Error()}
	}
	kill := func() { syscall.Kill(-pid, syscall.SIGKILL) } // its group, which it can't leave

	ended := make(chan syscall.WaitStatus, 1)
	reaped := make(chan struct{})
	go func() {
		defer close(reaped)
		for {
			var ws syscall.WaitStatus
			got, err := syscall.Wait4(waitFor(pid), &ws, 0, nil)
			switch {
			case errors.Is(err, syscall.EINTR):
			case err != nil:
				return // no children are left
			case got == pid && (ws.Exited() || ws.Signaled()):
				kill() // what it left running
				ended <- ws
			}
		}
	}()

	st := status{}
	timeout := time.NewTimer(sp.Limits.Time)
	defer timeout.Stop()
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for st.Why == 0 {
		select {
		case ws := <-ended:
			st = status{Why: exited, Code: ws.ExitStatus()}
			if ws.Signaled() {
				switch ws.Signal() {
				case syscall.SIGKILL: // not from here: the system ran out of memory
					st.Why = overMemory
				case syscall.SIGXFSZ:
					st.Why = overOutput
				case syscall.SIGXCPU:
					st.Why = overTime
				}
			}
		case <-gone:
			st.Why = abandoned
		case <-timeout.C:
			st.Why = overTime
		case <-tick.C:
			if memory, processes := usage(pid); memory > sp.Limits.Memory || processes > sp.Limits.Processes {
				st.Why = overMemory
			}
		}
		// Also once it has ended, for what it wrote last.
		if st.Why == 0 || st.Why == exited {
			if s, n := folder(sp.Dir); s-size > sp.Limits.Output+scratchBytes || n-files > sp.Limits.Files+scratchFiles {
				st.Why = overOutput
			}
		}
	}
	kill()
	<-reaped
	if sp.UnixSockets {
		sweepSockets(userOf(pid, sp.Without))
	}
	if detail, _ := io.ReadAll(failed); len(detail) > 0 {
		st = status{Why: notStarted, Detail: string(detail)}
	}
	return st
}

// launch starts tool-exec in a process group of its own, and feeds the tool its
// input. What it writes to failed is why the tool could not be started.
func launch(sp spec) (pid int, failed *os.File, err error) {
	self, err := os.Executable()
	if err != nil {
		return 0, nil, err
	}
	stdin := sp.Stdin
	sp.Stdin = nil
	config, err := json.Marshal(sp)
	if err != nil {
		return 0, nil, err
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		return 0, nil, err
	}
	defer inR.Close()
	failed, failedW, err := os.Pipe()
	if err != nil {
		return 0, nil, err
	}
	defer failedW.Close()
	pid, err = syscall.ForkExec(self, []string{self, execArg, string(config)}, &syscall.ProcAttr{
		Env:   []string{},
		Files: []uintptr{inR.Fd(), 1, 2, failedW.Fd()},
		Sys:   &syscall.SysProcAttr{Setpgid: true},
	})
	if err != nil {
		return 0, nil, err
	}
	go func() {
		inW.Write(stdin)
		inW.Close()
	}()
	return pid, failed, nil
}

// sweepSockets removes what a killed LibreOffice leaves in /tmp, the only place
// it puts its socket: those of the user of the tool that nobody listens to.
func sweepSockets(user int) {
	names, _ := filepath.Glob("/tmp/OSL_PIPE_*")
	for _, name := range names {
		var info syscall.Stat_t
		if syscall.Lstat(name, &info) != nil || info.Mode&syscall.S_IFMT != syscall.S_IFSOCK || int(info.Uid) != user {
			continue
		}
		conn, err := net.Dial("unix", name)
		if err == nil {
			conn.Close()
		} else if errors.Is(err, syscall.ECONNREFUSED) {
			os.Remove(name)
		}
	}
}

// folder is how much and how many files dir holds.
func folder(dir string) (size int64, files int) {
	filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil // it went away meanwhile
		}
		files++
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			size += info.Size()
		}
		return nil
	})
	return size, files
}
