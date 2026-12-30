//go:build linux || darwin

package native

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"net"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	watchEvery = 50 * time.Millisecond
	// What the folder may hold besides the output: temporary files, a profile.
	scratchBytes = 64 << 20
	scratchFiles = 1000
	// What a run leaves free on the disk. A file that was removed while it is
	// open is in no folder, but it does take up room.
	leastFree = 256 << 20
)

// guard is the whole life of a tool-guard process, which is given the folder of
// the run: it reads a spec from its input, runs the tool, and says how it went on
// file 3. It leaves nothing behind, whatever happens to the tool or to the
// process that asked.
func guard(args []string) int {
	if len(args) != 3 {
		return 1
	}
	dir := args[2]
	defer removeFolder(dir)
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
		return 1 // the caller is gone
	}
	sp.Dir = dir
	gone := make(chan struct{})
	go func() {
		io.Copy(io.Discard, in) // nothing more is sent: it ends when the caller does
		close(gone)
	}()

	json.NewEncoder(report).Encode(watch(sp, gone))
	<-gone // the caller has read the results, or was killed
	return 0
}

// watch runs the tool and waits until it and everything it started is gone.
func watch(sp spec, gone <-chan struct{}) status {
	places := openPlaces(sp.Without)
	size, files := folder(sp.Dir, math.MaxInt)
	pid, failed, err := launch(sp)
	if err != nil {
		return status{Why: notStarted, Detail: err.Error()}
	}
	kill := func() { syscall.Kill(-pid, syscall.SIGKILL) } // its group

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
	lastLook := time.Now()
	for st.Why == 0 {
		var strayBytes int64
		var strayFiles int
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
			if len(places) > 0 && time.Since(lastLook) > time.Second { // they are not only its own
				lastLook = time.Now()
				strayBytes, strayFiles = strays(places, sp.Dir, ownUser(pid), false)
			}
		}
		// Also once it has ended, for what it wrote last.
		if st.Why == 0 || st.Why == exited {
			most := sp.Limits.Files + scratchFiles
			s, n := folder(sp.Dir, files+most)
			if s+strayBytes-size > sp.Limits.Output+scratchBytes || n+strayFiles-files > most || full(sp.Dir, leastFree) {
				st.Why = overOutput
			}
		}
	}
	kill()
	if st.Why != exited {
		syscall.Kill(pid, syscall.SIGKILL) // on a Mac it could have changed groups
	}
	<-reaped
	strays(places, sp.Dir, ownUser(pid), true)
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
	pid, err = syscall.ForkExec(self, []string{self, execArg, sp.Dir, string(config)}, &syscall.ProcAttr{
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

// full tells whether the disk that dir is on has less than least bytes left.
func full(dir string, least uint64) bool {
	var disk syscall.Statfs_t
	return syscall.Statfs(dir, &disk) == nil && uint64(disk.Bavail)*uint64(disk.Bsize) < least
}

// folder is how much and how many files dir holds. It stops counting past most.
func folder(dir string, most int) (size int64, files int) {
	survey(dir, func(_ *os.Root, _ string, info fs.FileInfo) bool {
		files++
		if info.Mode().IsRegular() {
			size += info.Size()
		}
		return files <= most
	})
	return size, files
}

// strays is the same for what a user has in places, leaving out dir. It can
// remove it too.
func strays(places []string, dir string, user int, remove bool) (size int64, files int) {
	for _, place := range places {
		survey(place, func(root *os.Root, name string, info fs.FileInfo) bool {
			owner, ok := info.Sys().(*syscall.Stat_t)
			if !ok || int(owner.Uid) != user || strings.HasPrefix(filepath.Join(place, name)+"/", dir+"/") {
				return true
			}
			files++
			if info.Mode().IsRegular() {
				size += info.Size()
			}
			if remove {
				root.RemoveAll(name)
			}
			return true
		})
	}
	return size, files
}

// survey calls see for all there is in dir, until see gives false. The tool may
// be changing it meanwhile, so nothing is opened but folders inside dir. A
// folder it has closed is opened again: this process can, being root or the
// same user.
func survey(dir string, see func(root *os.Root, name string, info fs.FileInfo) bool) {
	if info, err := os.Lstat(dir); err == nil && closed(info) {
		os.Chmod(dir, 0o700)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	var look func(name string) bool
	look = func(name string) bool {
		f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return true // it went away
		}
		names, _ := f.Readdirnames(-1)
		f.Close()
		for _, n := range names {
			n = path.Join(name, n)
			info, err := root.Lstat(n)
			if err != nil {
				continue
			}
			if !see(root, n, info) {
				return false
			}
			if !info.IsDir() {
				continue
			}
			if closed(info) {
				root.Chmod(n, 0o700)
			}
			if !look(n) {
				return false
			}
		}
		return true
	}
	look(".")
}

// closed tells whether this process can't look into a folder of the tool.
func closed(info fs.FileInfo) bool {
	return os.Geteuid() != 0 && info.IsDir() && info.Mode().Perm()&0o700 != 0o700
}

// removeFolder removes the folder of a run, whatever the tool did to it.
func removeFolder(dir string) {
	if os.RemoveAll(dir) != nil {
		survey(dir, func(*os.Root, string, fs.FileInfo) bool { return true })
		os.RemoveAll(dir)
	}
}
