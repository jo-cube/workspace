package main

import "golang.org/x/sys/unix"

const nativeArch = unix.AUDIT_ARCH_AARCH64

var openCalls = []openCall{{unix.SYS_OPENAT, 2}}
