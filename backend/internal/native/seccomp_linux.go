//go:build amd64 || arm64

package native

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// Calls that came after the syscall package was frozen. They have the same
// number everywhere.
const (
	sysPidfdSignal  = 424
	sysPidfdGetfd   = 438
	sysClone3       = 435
	sysIoUringSetup = 425
	sysIoUringEnter = 426
	sysIoUringReg   = 427
	sysOpenTree     = 428
	sysMoveMount    = 429
	sysFsopen       = 430
	sysFsconfig     = 431
	sysFsmount      = 432
	sysFspick       = 433
	sysMountSetattr = 442
	sysOpenTreeAttr = 467
	retAllow        = 0x7fff0000
	retKill         = 0x80000000
	retErrno        = 0x00050000
	cloneNamespaces = 0x7e020000 // every CLONE_NEW flag clone takes
	modeFilter      = 2
	offsetNumber    = 0 // in struct seccomp_data
	offsetArch      = 4
	offsetFirstArg  = 16 // the low half of each, on a little-endian machine
	offsetSecondArg = 24
	socketType      = 0xf // without the flags that come with it
	x32Bit          = 0x40000000
)

// deniedCalls are what no tool here needs and a hijacked one could use: to
// reach other processes, to leave its group, to hold memory that is not counted
// as its own, or to try its luck with the kernel. Without connect, a tool that
// may have sockets can only wait for somebody to talk to it.
var deniedCalls = append([]uint32{
	syscall.SYS_PTRACE, syscall.SYS_SETSID, syscall.SYS_SETPGID,
	syscall.SYS_MOUNT, syscall.SYS_UMOUNT2, syscall.SYS_PIVOT_ROOT, syscall.SYS_CHROOT,
	sysOpenTree, sysMoveMount, sysFsopen, sysFsconfig, sysFsmount, sysFspick, sysMountSetattr, sysOpenTreeAttr,
	syscall.SYS_UNSHARE, sysPidfdGetfd, sysPidfdSignal,
	syscall.SYS_CONNECT, syscall.SYS_TKILL, syscall.SYS_RT_SIGQUEUEINFO, syscall.SYS_RT_TGSIGQUEUEINFO,
	syscall.SYS_SHMGET, syscall.SYS_SHMAT, syscall.SYS_SHMCTL, syscall.SYS_MSGGET, syscall.SYS_SEMGET, syscall.SYS_MQ_OPEN,
	syscall.SYS_KEYCTL, syscall.SYS_ADD_KEY, syscall.SYS_REQUEST_KEY,
	syscall.SYS_INIT_MODULE, syscall.SYS_DELETE_MODULE, syscall.SYS_KEXEC_LOAD,
	syscall.SYS_PERF_EVENT_OPEN, syscall.SYS_QUOTACTL, syscall.SYS_ACCT, syscall.SYS_SWAPON, syscall.SYS_SWAPOFF,
	syscall.SYS_REBOOT, syscall.SYS_SETTIMEOFDAY,
}, deniedHere...)

// missingCalls answer as if the kernel were older, and libraries do without.
// io_uring could open sockets behind the filter's back, and the filter can't see
// the flags of clone3. The files memfd_create makes are in no folder, where the
// guard would count them.
var missingCalls = []uint32{sysClone3, sysIoUringSetup, sysIoUringEnter, sysIoUringReg, sysMemfdCreate}

func op(code uint16, k uint32) syscall.SockFilter { return syscall.SockFilter{Code: code, K: k} }
func load(offset uint32) syscall.SockFilter {
	return op(syscall.BPF_LD|syscall.BPF_W|syscall.BPF_ABS, offset)
}
func ret(k uint32) syscall.SockFilter { return op(syscall.BPF_RET|syscall.BPF_K, k) }

// unless skips the next n instructions when the comparison is false.
func unless(compare uint16, k uint32, n uint8) syscall.SockFilter {
	return syscall.SockFilter{Code: syscall.BPF_JMP | compare | syscall.BPF_K, Jf: n, K: k}
}

// callFilter is the program the kernel runs on every call of the tool, which has
// the process id self.
func callFilter(unixSockets bool, self int) []syscall.SockFilter {
	const denied = retErrno | uint32(syscall.EPERM)
	is := uint16(syscall.BPF_JEQ)
	f := []syscall.SockFilter{
		load(offsetArch),
		{Code: syscall.BPF_JMP | syscall.BPF_JEQ | syscall.BPF_K, Jt: 1, K: auditArch},
		ret(retKill),
		load(offsetNumber),
	}
	if runtime.GOARCH == "amd64" {
		f = append(f, unless(syscall.BPF_JGE, x32Bit, 1), ret(retKill))
	}
	// Each of these ends with an answer, so what comes after still has the number
	// of the call loaded.
	on := func(nr uint32, then ...syscall.SockFilter) {
		f = append(append(f, unless(is, nr, uint8(len(then)))), then...)
	}
	for _, nr := range deniedCalls {
		on(nr, ret(denied))
	}
	for _, nr := range missingCalls {
		on(nr, ret(retErrno|uint32(syscall.ENOSYS)))
	}
	on(syscall.SYS_CLONE,
		load(offsetFirstArg),
		unless(syscall.BPF_JSET, cloneNamespaces, 1),
		ret(denied),
		ret(retAllow))
	// Only on itself: 0 is the process that calls, or its group. A child of the
	// tool has another number, and can only say 0.
	for _, nr := range []uint32{syscall.SYS_KILL, syscall.SYS_TGKILL, sysPrlimit64} {
		on(nr,
			load(offsetFirstArg),
			unless(is, 0, 1),
			ret(retAllow),
			unless(is, uint32(self), 1),
			ret(retAllow),
			ret(denied))
	}
	// Streams on this computer. Unlike a datagram, a stream can't be sent to an
	// address, so without connect it reaches nobody.
	stream := []syscall.SockFilter{
		load(offsetFirstArg),
		unless(is, syscall.AF_UNIX, 4),
		load(offsetSecondArg),
		op(syscall.BPF_ALU|syscall.BPF_AND|syscall.BPF_K, socketType),
		unless(is, syscall.SOCK_STREAM, 1),
		ret(retAllow),
		ret(denied),
	}
	on(syscall.SYS_SOCKETPAIR, stream...)
	if unixSockets {
		on(syscall.SYS_SOCKET, stream...)
	} else {
		on(syscall.SYS_SOCKET, ret(denied))
	}
	return append(f, ret(retAllow))
}

// filterCalls puts the filter on this thread and all that comes from it.
func filterCalls(unixSockets bool) error {
	f := callFilter(unixSockets, os.Getpid())
	return prctlPointer(prSetSeccomp, modeFilter, unsafe.Pointer(&syscall.SockFprog{Len: uint16(len(f)), Filter: &f[0]}))
}

func prctlPointer(option, arg uintptr, p unsafe.Pointer) error {
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, option, arg, uintptr(p)); errno != 0 {
		return errno
	}
	return nil
}
