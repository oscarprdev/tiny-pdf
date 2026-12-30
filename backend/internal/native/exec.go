//go:build linux || darwin

package native

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"runtime"
	"syscall"
	"time"
)

// toolExec is the whole life of a tool-exec process: it gives up what the tool
// must not have and becomes the tool. Whatever goes wrong before that is
// written to file 3, and the tool is not started.
func toolExec(args []string) int {
	syscall.CloseOnExec(3)
	var sp spec
	err := fmt.Errorf("nothing to run")
	if len(args) == 4 {
		err = json.Unmarshal([]byte(args[3]), &sp)
		sp.Dir = args[2]
	}
	if err == nil {
		// Some of what is given up belongs to a thread. The one that gives it up
		// is the one that becomes the tool.
		runtime.LockOSThread()
		syscall.Umask(0o077) // what it makes outside its folder, a socket, is its own
		err = become(sp)
	}
	os.NewFile(3, "failed").WriteString(err.Error())
	return 1
}

// limitProcess sets the limits the system keeps for each process by itself. The
// guard keeps those of all of them together.
func limitProcess(l Limits) error {
	seconds := uint64(l.Time/time.Second+1) * uint64(runtime.NumCPU())
	for _, r := range []struct {
		what  int
		value uint64
	}{
		{syscall.RLIMIT_CORE, 0}, // a crash writes no file with what was in memory
		{syscall.RLIMIT_CPU, seconds},
		{syscall.RLIMIT_FSIZE, uint64(l.Output) + scratchBytes + 1<<20}, // past what the guard lets the folder grow
		{syscall.RLIMIT_NOFILE, 256},
	} {
		if err := setLimit(r.what, r.value); err != nil {
			return fmt.Errorf("limits: %w", err)
		}
	}
	return nil
}

func setLimit(what int, value uint64) error {
	var now syscall.Rlimit
	if err := syscall.Getrlimit(what, &now); err != nil {
		return err
	}
	value = min(value, now.Max) // only root may raise it
	return syscall.Setrlimit(what, &syscall.Rlimit{Cur: value, Max: value})
}

// probe runs as a tool, and exits with 0 when it is shut in.
func probe() int {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:9", time.Second)
	if err == nil {
		conn.Close()
	}
	if isDenied(err) {
		return 0
	}
	return 1
}
