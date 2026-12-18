package main

import "golang.org/x/sys/unix"

const nativeArch = unix.AUDIT_ARCH_X86_64

// creat always opens for writing.
var openCalls = []openCall{{unix.SYS_OPEN, 1}, {unix.SYS_OPENAT, 2}}
