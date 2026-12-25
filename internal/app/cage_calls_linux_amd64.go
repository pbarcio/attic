package app

import "golang.org/x/sys/unix"

const auditArch = unix.AUDIT_ARCH_X86_64

// opening: the calls that open a file, and which argument says how.
var opening = map[int]uint32{unix.SYS_OPENAT: 2, unix.SYS_OPEN: 1}

// neverHere are the older names of the same things.
var neverHere = []int{unix.SYS_CREAT, unix.SYS_UNLINK, unix.SYS_RENAME, unix.SYS_RENAMEAT, unix.SYS_LINK, unix.SYS_SYMLINK, unix.SYS_MKDIR, unix.SYS_RMDIR, unix.SYS_MKNOD, unix.SYS_CHMOD, unix.SYS_CHOWN, unix.SYS_LCHOWN, unix.SYS_UTIME, unix.SYS_UTIMES, unix.SYS_FUTIMESAT}
