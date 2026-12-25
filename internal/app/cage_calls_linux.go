//go:build linux && (amd64 || arm64)

package app

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

// mute is the second lock, and it is there on every Linux: whatever a picture makes of the program that opening it, that program
// has no network, can't touch another one, and can't change, delete or write over a file. Where Landlock is missing it could still
// read. But it couldn't tell anybody.
func mute() error {
	const no = unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)
	const yes = unix.SECCOMP_RET_ALLOW
	const nr, arch, args = 0, 4, 16 // where these are in what the kernel shows; of each argument the lower half is enough
	load := func(at uint32) unix.SockFilter {
		return unix.SockFilter{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: at}
	}
	and := func(k uint32) unix.SockFilter {
		return unix.SockFilter{Code: unix.BPF_ALU | unix.BPF_AND | unix.BPF_K, K: k}
	}
	is := func(k uint32, then, not uint8) unix.SockFilter {
		return unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: k, Jt: then, Jf: not}
	}
	end := func(k uint32) unix.SockFilter { return unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: k} }

	p := []unix.SockFilter{load(arch), is(auditArch, 1, 0), end(unix.SECCOMP_RET_KILL_PROCESS), load(nr),
		// on a PC the same calls have a second set of numbers
		{Code: unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K, K: 0x40000000, Jt: 0, Jf: 1}, end(unix.SECCOMP_RET_KILL_PROCESS)}
	for _, n := range append(never, neverHere...) {
		p = append(p, is(uint32(n), 0, 1), end(no))
	}
	for n, arg := range opening { // only for reading, or a file without a name that is gone afterwards
		p = append(p, is(uint32(n), 0, 8), load(args+8*arg),
			and(unix.O_TMPFILE), is(unix.O_TMPFILE, 3, 0), load(args+8*arg),
			and(unix.O_ACCMODE|unix.O_CREAT|unix.O_TRUNC|unix.O_APPEND), is(0, 0, 1),
			end(yes), end(no))
		// is(O_TMPFILE) jumps to end(yes); is(0) falls into it or steps over to end(no)
	}
	p = append(p, end(yes))
	prog := unix.SockFprog{Len: uint16(len(p)), Filter: &p[0]}
	return unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&prog)), 0, 0)
}

// never is what a program that opening a picture has no business with.
var never = []int{
	// the network, and everything else that leads out
	unix.SYS_SOCKET, unix.SYS_SOCKETPAIR, unix.SYS_CONNECT, unix.SYS_BIND, unix.SYS_LISTEN, unix.SYS_ACCEPT, unix.SYS_ACCEPT4, unix.SYS_SENDTO, unix.SYS_SENDMSG, unix.SYS_SENDMMSG,
	unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER, unix.SYS_MQ_OPEN, unix.SYS_MSGGET, unix.SYS_SEMGET, unix.SYS_SHMGET,
	// files: the ways to open one that can't be looked into, and all that changes something
	unix.SYS_OPENAT2, unix.SYS_OPEN_BY_HANDLE_AT, unix.SYS_TRUNCATE, unix.SYS_UNLINKAT, unix.SYS_RENAMEAT2, unix.SYS_LINKAT, unix.SYS_SYMLINKAT, unix.SYS_MKDIRAT, unix.SYS_MKNODAT,
	unix.SYS_FCHMOD, unix.SYS_FCHMODAT, unix.SYS_FCHMODAT2, unix.SYS_FCHOWN, unix.SYS_FCHOWNAT, unix.SYS_UTIMENSAT, unix.SYS_SETXATTR, unix.SYS_LSETXATTR, unix.SYS_FSETXATTR, unix.SYS_REMOVEXATTR, unix.SYS_LREMOVEXATTR, unix.SYS_FREMOVEXATTR,
	// other programs, and the system itself
	unix.SYS_PTRACE, unix.SYS_PROCESS_VM_READV, unix.SYS_PROCESS_VM_WRITEV, unix.SYS_KILL, unix.SYS_TKILL, unix.SYS_PIDFD_OPEN, unix.SYS_PIDFD_GETFD, unix.SYS_PIDFD_SEND_SIGNAL, unix.SYS_KCMP,
	unix.SYS_UNSHARE, unix.SYS_SETNS, unix.SYS_MOUNT, unix.SYS_UMOUNT2, unix.SYS_PIVOT_ROOT, unix.SYS_CHROOT, unix.SYS_FSOPEN, unix.SYS_FSMOUNT, unix.SYS_OPEN_TREE, unix.SYS_MOVE_MOUNT, unix.SYS_MOUNT_SETATTR,
	unix.SYS_BPF, unix.SYS_PERF_EVENT_OPEN, unix.SYS_USERFAULTFD, unix.SYS_KEYCTL, unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY,
}
