package app

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Cage turns this process into another program that can do next to nothing: it reads the system's own libraries, writes
// into one folder, and has no network. Pictures come from anybody, and the programs that read them have had holes before.
// (attic cage <folder> <program> …; Linux's Landlock does it, without any rights of its own.)
func Cage(dir, program string, args []string) error {
	runtime.LockOSThread() // the rules are for this thread, and the program takes its place
	// if memory runs out, this goes first and not Attic
	os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0)
	time := uint64(40) // seconds
	if os.Getenv(quiet) != "" {
		time = 120
		unix.Setpriority(unix.PRIO_PROCESS, 0, 19)
		unix.Syscall(unix.SYS_IOPRIO_SET, 1, 0, 3<<13) // the disk only when nobody else wants it
	}
	unix.Setrlimit(unix.RLIMIT_CPU, &unix.Rlimit{Cur: time, Max: time + 5})
	unix.Setrlimit(unix.RLIMIT_FSIZE, &unix.Rlimit{Cur: 512 << 20, Max: 512 << 20})
	unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{})
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	// an older system, or one where it is turned off, goes without
	if version, _, no := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION); no == 0 {
		if err := lock(int(version), dir); err != nil {
			return err
		}
	}
	if err := mute(); err != nil {
		return err
	}
	return syscall.Exec(program, append([]string{program}, args...), os.Environ())
}

// caged says whether this system can do it.
func caged() bool {
	_, _, no := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	return no == 0
}

func lock(version int, dir string) error {
	const read = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR
	const write = unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE
	rules := unix.LandlockRulesetAttr{Handled_access_fs: 1<<13 - 1} // everything the first version knows
	size := unsafe.Sizeof(rules.Handled_access_fs)
	more := uint64(0)
	if version >= 2 {
		rules.Handled_access_fs |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if version >= 3 {
		rules.Handled_access_fs |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
		more = unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	if version >= 4 {
		rules.Handled_access_net = unix.LANDLOCK_ACCESS_NET_BIND_TCP | unix.LANDLOCK_ACCESS_NET_CONNECT_TCP
		size = unsafe.Offsetof(rules.Handled_access_net) + unsafe.Sizeof(rules.Handled_access_net)
	}
	fd, _, no := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&rules)), size, 0)
	if no != 0 {
		return no
	}
	defer unix.Close(int(fd))
	for _, r := range []struct {
		path string
		may  uint64
	}{{"/usr", read}, {"/lib", read}, {"/lib64", read}, {"/etc/fonts", read}, {dir, write | more}} {
		at, err := unix.Open(r.path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if err != nil {
			if r.path == dir {
				return err
			}
			continue
		}
		rule := unix.LandlockPathBeneathAttr{Allowed_access: r.may, Parent_fd: int32(at)}
		_, _, no := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, fd, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
		unix.Close(at)
		if no != 0 {
			return no
		}
	}
	if _, _, no := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); no != 0 {
		return no
	}
	return nil
}
