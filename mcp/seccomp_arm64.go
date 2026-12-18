package main

import "golang.org/x/sys/unix"

const nativeArch = unix.AUDIT_ARCH_AARCH64

// The number of keyctl for 32-bit ARM programs.
const keyctl32 = 311

var openCalls = []openCall{{unix.SYS_OPENAT, 2}}
