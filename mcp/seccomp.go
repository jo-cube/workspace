package main

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

// closeGaps refuses the system calls that get around Landlock: keyctl on every kernel, and before
// version 3 (Linux 6.2) also those that empty a file.
func closeGaps(version int) error {
	filter := keyctlFilter()
	if version < 3 {
		filter = gapFilter()
	}
	program := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	return unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&program)), 0, 0)
}

const (
	// Offsets in struct seccomp_data. Both processors store the low half of an argument first.
	number, arch, arguments = 0, 4, 16

	load   = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
	and    = unix.BPF_ALU | unix.BPF_AND | unix.BPF_K
	equal  = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
	above  = unix.BPF_JMP | unix.BPF_JGT | unix.BPF_K
	anyBit = unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K
	end    = unix.BPF_RET | unix.BPF_K

	fail = unix.SECCOMP_RET_ERRNO
)

// keyctlFilter refuses only keyctl, which takes off Landlock on kernels without the fix for CVE-2024-42318.
// The kernel's version does not tell whether it has the fix.
func keyctlFilter() []unix.SockFilter {
	return []unix.SockFilter{
		{Code: load, K: arch},
		{Code: equal, K: nativeArch, Jf: 4},
		{Code: load, K: number},
		// x32 programs, on AMD64, add 1<<30 to the number.
		{Code: and, K: 1<<30 - 1},
		{Code: equal, K: unix.SYS_KEYCTL, Jt: 3},
		{Code: end, K: unix.SECCOMP_RET_ALLOW},
		{Code: load, K: number},
		{Code: equal, K: keyctl32, Jf: 1},
		{Code: end, K: fail | uint32(unix.EPERM)},
		{Code: end, K: unix.SECCOMP_RET_ALLOW},
	}
}

// gapFilter refuses to empty a file, except by opening it for writing, which Landlock does control.
// A filter sees the arguments of a system call, but not the memory that they point to.
func gapFilter() []unix.SockFilter {
	filter := []unix.SockFilter{
		// 32-bit programs number their calls differently.
		{Code: load, K: arch},
		{Code: equal, K: nativeArch, Jt: 1},
		{Code: end, K: unix.SECCOMP_RET_KILL_PROCESS},
		{Code: load, K: number},
		// So does x32, with numbers from 1<<30.
		{Code: above, K: 1<<30 - 1, Jf: 1},
		{Code: end, K: fail | uint32(unix.ENOSYS)},
	}
	for _, refused := range []struct {
		call  uint32
		errno unix.Errno
	}{
		{unix.SYS_TRUNCATE, unix.EACCES},
		// The flags are in memory. ENOSYS lets programs fall back to openat, or to calls without a ring.
		{unix.SYS_OPENAT2, unix.ENOSYS},
		{unix.SYS_IO_URING_SETUP, unix.ENOSYS},
		// See keyctlFilter.
		{unix.SYS_KEYCTL, unix.EPERM},
	} {
		filter = append(filter,
			unix.SockFilter{Code: equal, K: refused.call, Jf: 1},
			unix.SockFilter{Code: end, K: fail | uint32(refused.errno)})
	}
	for _, open := range openCalls {
		// O_TRUNC works without write access too, and then Landlock does not ask for the right to write.
		filter = append(filter,
			unix.SockFilter{Code: equal, K: open.call, Jf: 7},
			unix.SockFilter{Code: load, K: arguments + 8*open.flags},
			unix.SockFilter{Code: anyBit, K: unix.O_TRUNC, Jf: 3},
			unix.SockFilter{Code: and, K: unix.O_ACCMODE},
			unix.SockFilter{Code: equal, K: unix.O_WRONLY, Jt: 1},
			unix.SockFilter{Code: equal, K: unix.O_RDWR, Jf: 1},
			unix.SockFilter{Code: end, K: unix.SECCOMP_RET_ALLOW},
			unix.SockFilter{Code: end, K: fail | uint32(unix.EACCES)})
	}
	return append(filter, unix.SockFilter{Code: end, K: unix.SECCOMP_RET_ALLOW})
}

// openCall is a system call that opens a file, and the position of its flags.
type openCall struct{ call, flags uint32 }
