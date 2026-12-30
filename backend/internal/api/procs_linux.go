package api

import (
	"errors"
	"syscall"
	"time"
)

// ownGroup starts a worker in a process group of its own.
func ownGroup() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// reap waits for what a killed worker left behind. The guard of a tool outlives
// its worker for as long as it takes to clean up, and in a container it is this
// process, the first one, that has to see it off.
func reap(group int) {
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if _, err := syscall.Wait4(-group, nil, syscall.WNOHANG, nil); err != nil && !errors.Is(err, syscall.EINTR) {
			return // none of it is ours
		}
	}
}
