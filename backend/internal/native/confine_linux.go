package native

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// What keeps a tool in on Linux. Each layer holds on its own:
//
//   - seccomp closes the network and the parts of the kernel no tool needs,
//     and keeps the tool in its process group, where the guard can kill it.
//   - a user of its own, when the server is root, as it is in the container:
//     the files and processes of the server and of other runs are closed to it.
//   - Landlock, where the kernel has it: only the system's programs and the
//     folder of the run can be opened.
//
// Without seccomp, or without one of the other two, nothing is run.

// The layers a test can leave out.
const (
	withoutUser     = "user"
	withoutLandlock = "landlock"
)

const (
	prSetDumpable       = 4
	prSetSeccomp        = 22
	prSetChildSubreaper = 36
	prSetNoNewPrivs     = 38
	rlimitNproc         = 6
)

func prctl(option, arg uintptr) error {
	if _, _, errno := syscall.RawSyscall6(syscall.SYS_PRCTL, option, arg, 0, 0, 0, 0); errno != 0 {
		return errno
	}
	return nil
}

// Harden closes this process to the others of its user: what /proc says of it,
// above all its environment, which holds the server's secrets.
func Harden() { prctl(prSetDumpable, 0) }

// adoptOrphans makes this process the parent of whatever its children leave
// running, so it can wait for all of it.
func adoptOrphans() { prctl(prSetChildSubreaper, 1) }

func waitFor(int) int { return -1 }

func isDenied(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)
}

func become(sp spec) error {
	program, err := filepath.EvalSymlinks(sp.Path)
	if err != nil {
		return err
	}
	if err := os.Chdir(sp.Dir); err != nil {
		return err
	}
	if err := limitProcess(sp.Limits); err != nil {
		return err
	}
	// Landlock is prepared before the change of user, who may not reach the
	// folder of the program.
	rules := -1
	var noLandlock error = errors.New("left out")
	if sp.Without != withoutLandlock {
		rules, noLandlock = landlockRules(sp.Dir, installFolder(program), sp.UnixSockets)
	}
	switch own := os.Geteuid() == 0 && sp.Without != withoutUser; {
	case own:
		if err := becomeUser(sp.Dir, ownUser(os.Getpid())); err != nil {
			return fmt.Errorf("a user of its own: %w", err)
		}
		// The system counts processes by user, so this only works for one that
		// is not shared.
		if err := setLimit(rlimitNproc, uint64(sp.Limits.Processes)); err != nil {
			return fmt.Errorf("limits: %w", err)
		}
	case noLandlock != nil:
		return fmt.Errorf("the server is not root, and the files of this computer can't be hidden: %w", noLandlock)
	}
	if err := prctl(prSetNoNewPrivs, 1); err != nil {
		return fmt.Errorf("no_new_privs: %w", err)
	}
	if noLandlock == nil {
		if _, _, errno := syscall.RawSyscall(sysLandlockRestrictSelf, uintptr(rules), 0, 0); errno != 0 {
			return fmt.Errorf("landlock: %w", errno)
		}
	}
	if err := filterCalls(sp.UnixSockets); err != nil {
		return fmt.Errorf("seccomp: %w", err)
	}
	// What one process may have without using it. The guard counts what is used.
	if err := setLimit(syscall.RLIMIT_DATA, uint64(max(2*sp.Limits.Memory, 256<<20))); err != nil {
		return fmt.Errorf("limits: %w", err)
	}
	return fmt.Errorf("%s: %w", sp.Path, syscall.Exec(sp.Path, append([]string{sp.Path}, sp.Args...), sp.Env))
}

// ownUser is a user id nobody has, and no other tool running now.
func ownUser(pid int) int { return 20000 + pid%40000 }

// userOf is the user the tool with this process id runs as.
func userOf(pid int, without string) int {
	if os.Geteuid() == 0 && without != withoutUser {
		return ownUser(pid)
	}
	return os.Geteuid()
}

func becomeUser(dir string, id int) error {
	err := filepath.WalkDir(dir, func(name string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(name, id, id)
	})
	if err != nil {
		return err
	}
	if err := syscall.Setgroups(nil); err != nil {
		return err
	}
	if err := syscall.Setgid(id); err != nil {
		return err
	}
	return syscall.Setuid(id)
}

// Landlock, from <linux/landlock.h>.
const (
	sysLandlockCreateRuleset = 444
	sysLandlockAddRule       = 445
	sysLandlockRestrictSelf  = 446

	accessExecute   = 1 << 0
	accessWriteFile = 1 << 1
	accessReadFile  = 1 << 2
	accessReadDir   = 1 << 3
	accessRemove    = 1 << 5
	accessMakeSock  = 1 << 9
	accessRefer     = 1 << 13 // from version 2
	accessTruncate  = 1 << 14 // 3
	accessIoctlDev  = 1 << 15 // 5
	accessAll       = 1<<16 - 1

	netAll   = 1<<0 | 1<<1 // bind and connect over TCP, from version 4
	scopeAll = 1<<0 | 1<<1 // abstract unix sockets and signals, from version 6

	oPath = 0x200000
)

// What a tool may read besides its folder and the one its program is in. None of
// it is the user's, and no other app is installed there with its files.
var systemPaths = []string{
	"/usr/bin", "/usr/sbin", "/usr/lib", "/usr/lib32", "/usr/lib64", "/usr/libx32", "/usr/libexec", "/usr/share",
	"/usr/local/bin", "/usr/local/lib", "/usr/local/share",
	"/lib", "/lib32", "/lib64", "/libx32", "/bin", "/sbin", "/etc",
	"/var/cache/fontconfig", "/var/lib/libreoffice",
	"/proc/self",
}

var devices = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom"}

// installFolder is what belongs to a program: all of /opt/name for one in there,
// the folder it is in for any other.
func installFolder(program string) string {
	if rest, ok := strings.CutPrefix(program, "/opt/"); ok {
		name, _, _ := strings.Cut(rest, "/")
		return "/opt/" + name
	}
	return filepath.Dir(program)
}

// openPlaces are the folders where the tool can write outside its own: none
// under Landlock, and otherwise those that are open to everyone. Only a tool
// with a user of its own runs without Landlock, so what it left there is known
// by its user.
func openPlaces(without string) []string {
	if os.Geteuid() != 0 || without == withoutUser {
		return nil
	}
	if version, errno := landlockVersion(); without != withoutLandlock && errno == 0 && version >= 2 {
		return nil
	}
	return []string{"/tmp", "/var/tmp", "/dev/shm", "/run/lock"}
}

func landlockVersion() (int, syscall.Errno) {
	version, _, errno := syscall.RawSyscall(sysLandlockCreateRuleset, 0, 0, 1)
	return int(version), errno
}

// landlockRules prepares the rules for this thread and gives back their file.
func landlockRules(dir, programDir string, sockets bool) (int, error) {
	version, errno := landlockVersion()
	if errno != 0 {
		return -1, fmt.Errorf("landlock: %w", errno)
	}
	if version < 2 { // the first can't rename from one folder to another
		return -1, errors.New("landlock: the kernel is too old")
	}
	handled := uint64(accessAll)
	if version < 5 {
		handled &^= accessIoctlDev
	}
	if version < 3 {
		handled &^= accessTruncate
	}
	attr := struct{ fs, net, scoped uint64 }{fs: handled}
	size := unsafe.Sizeof(attr.fs)
	if version >= 4 {
		attr.net, size = netAll, 2*unsafe.Sizeof(attr.fs)
	}
	if version >= 6 {
		attr.scoped, size = scopeAll, unsafe.Sizeof(attr)
	}
	set, _, errno := syscall.RawSyscall(sysLandlockCreateRuleset, uintptr(unsafe.Pointer(&attr)), size, 0)
	if errno != 0 {
		return -1, fmt.Errorf("landlock: %w", errno)
	}
	rules := int(set)
	if err := allow(rules, dir, handled); err != nil {
		return -1, err
	}
	for _, p := range append([]string{programDir}, systemPaths...) {
		if err := allow(rules, p, accessExecute|accessReadFile|accessReadDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return -1, err
		}
	}
	for _, p := range devices {
		if err := allow(rules, p, handled&(accessReadFile|accessWriteFile|accessTruncate|accessIoctlDev)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return -1, err
		}
	}
	if sockets {
		// LibreOffice starts itself again once its profile is set up, and has to
		// remove the socket of its first start. Reading and writing stay closed.
		if err := allow(rules, "/tmp", accessMakeSock|accessRemove); err != nil {
			return -1, err
		}
	}
	return rules, nil
}

func allow(rules int, name string, access uint64) error {
	fd, err := syscall.Open(name, oPath|syscall.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("landlock: %s: %w", name, err)
	}
	defer syscall.Close(fd)
	var info syscall.Stat_t
	if err := syscall.Fstat(fd, &info); err != nil {
		return err
	}
	if info.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		access &^= accessReadDir // means nothing for a file, and is refused
	}
	// struct landlock_path_beneath_attr is packed: 8 bytes and then 4.
	attr := struct {
		access uint64
		fd     int32
	}{access, int32(fd)}
	const pathBeneath = 1
	if _, _, errno := syscall.RawSyscall6(sysLandlockAddRule, uintptr(rules), pathBeneath, uintptr(unsafe.Pointer(&attr)), 0, 0, 0); errno != 0 {
		return fmt.Errorf("landlock: %s: %w", name, errno)
	}
	return nil
}

var pageSize = int64(os.Getpagesize())

// usage is the memory and the number of threads of a process group.
func usage(group int) (memory int64, threads int) {
	proc, err := os.Open("/proc")
	if err != nil {
		return 0, 0
	}
	defer proc.Close()
	names, _ := proc.Readdirnames(-1)
	for _, name := range names {
		if name[0] < '0' || name[0] > '9' {
			continue
		}
		stat, err := os.ReadFile("/proc/" + name + "/stat")
		if err != nil {
			continue // it ended meanwhile
		}
		// The name, in brackets, may have anything in it. What follows it counts
		// from the third field: state, parent, group.
		_, rest, _ := strings.Cut(string(stat[strings.LastIndexByte(string(stat), ')')+1:]), " ")
		f := strings.Fields(rest)
		if len(f) < 22 || f[2] != strconv.Itoa(group) {
			continue
		}
		n, _ := strconv.Atoi(f[17])
		pages, _ := strconv.ParseInt(f[21], 10, 64)
		memory += pages * pageSize
		threads += n
	}
	return memory, threads
}
