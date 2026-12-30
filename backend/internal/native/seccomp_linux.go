//go:build amd64 || arm64

package native

import (
	"runtime"
	"syscall"
	"unsafe"
)

// Calls that came after the syscall package was frozen. They have the same
// number everywhere.
const (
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
	offsetFirstArg  = 16 // its low half, on a little-endian machine
	x32Bit          = 0x40000000
)

// deniedCalls are what no tool here needs and a hijacked one could use: to
// reach other processes, to leave its group, or to try its luck with the kernel.
var deniedCalls = append([]uint32{
	syscall.SYS_PTRACE, syscall.SYS_SETSID, syscall.SYS_SETPGID,
	syscall.SYS_MOUNT, syscall.SYS_UMOUNT2, syscall.SYS_PIVOT_ROOT, syscall.SYS_CHROOT,
	sysOpenTree, sysMoveMount, sysFsopen, sysFsconfig, sysFsmount, sysFspick, sysMountSetattr, sysOpenTreeAttr,
	syscall.SYS_UNSHARE, sysPidfdGetfd,
	syscall.SYS_KEYCTL, syscall.SYS_ADD_KEY, syscall.SYS_REQUEST_KEY,
	syscall.SYS_INIT_MODULE, syscall.SYS_DELETE_MODULE, syscall.SYS_KEXEC_LOAD,
	syscall.SYS_PERF_EVENT_OPEN, syscall.SYS_QUOTACTL, syscall.SYS_ACCT, syscall.SYS_SWAPON, syscall.SYS_SWAPOFF,
	syscall.SYS_REBOOT, syscall.SYS_SETTIMEOFDAY,
}, deniedHere...)

// missingCalls answer as if the kernel were older, and libraries do without.
// io_uring could open sockets behind the filter's back, and the filter can't see
// the flags of clone3.
var missingCalls = []uint32{sysClone3, sysIoUringSetup, sysIoUringEnter, sysIoUringReg}

func op(code uint16, k uint32) syscall.SockFilter { return syscall.SockFilter{Code: code, K: k} }
func load(offset uint32) syscall.SockFilter {
	return op(syscall.BPF_LD|syscall.BPF_W|syscall.BPF_ABS, offset)
}
func ret(k uint32) syscall.SockFilter { return op(syscall.BPF_RET|syscall.BPF_K, k) }

// unless skips the next n instructions when the comparison is false.
func unless(compare uint16, k uint32, n uint8) syscall.SockFilter {
	return syscall.SockFilter{Code: syscall.BPF_JMP | compare | syscall.BPF_K, Jf: n, K: k}
}

// callFilter is the program the kernel runs on every call of the tool.
func callFilter(unixSockets bool) []syscall.SockFilter {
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
	for _, nr := range deniedCalls {
		f = append(f, unless(is, nr, 1), ret(denied))
	}
	for _, nr := range missingCalls {
		f = append(f, unless(is, nr, 1), ret(retErrno|uint32(syscall.ENOSYS)))
	}
	f = append(f,
		unless(is, syscall.SYS_CLONE, 4),
		load(offsetFirstArg),
		unless(syscall.BPF_JSET, cloneNamespaces, 1),
		ret(denied),
		ret(retAllow),
	)
	local := []syscall.SockFilter{
		load(offsetFirstArg),
		unless(is, syscall.AF_UNIX, 1),
		ret(retAllow),
		ret(denied),
	}
	f = append(f, unless(is, syscall.SYS_SOCKETPAIR, uint8(len(local))))
	f = append(f, local...)
	if unixSockets {
		f = append(f, unless(is, syscall.SYS_SOCKET, uint8(len(local))))
		f = append(f, local...)
	} else {
		f = append(f, unless(is, syscall.SYS_SOCKET, 1), ret(denied))
	}
	return append(f, ret(retAllow))
}

// filterCalls puts the filter on this thread and all that comes from it.
func filterCalls(unixSockets bool) error {
	f := callFilter(unixSockets)
	return prctlPointer(prSetSeccomp, modeFilter, unsafe.Pointer(&syscall.SockFprog{Len: uint16(len(f)), Filter: &f[0]}))
}

func prctlPointer(option, arg uintptr, p unsafe.Pointer) error {
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, option, arg, uintptr(p)); errno != 0 {
		return errno
	}
	return nil
}
