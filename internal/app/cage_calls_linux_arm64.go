package app

import "golang.org/x/sys/unix"

const auditArch = unix.AUDIT_ARCH_AARCH64

var opening = map[int]uint32{unix.SYS_OPENAT: 2}
var neverHere = []int{unix.SYS_RENAMEAT}
