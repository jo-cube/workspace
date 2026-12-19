package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	readAccess = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR
	// Every right that version 3 knows.
	allAccess = unix.LANDLOCK_ACCESS_FS_TRUNCATE<<1 - 1
	// The rights that the kernel accepts for something other than a directory.
	fileAccess = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE

	maxProcesses = 2048
)

// The newest Landlock version that the jail makes use of. Tests lower it to act like an older kernel.
var newestLandlock = 3

// Does with other calls what the jail refuses on an older kernel; see compat/compat.c.
var compatLibrary = "/usr/local/libexec/workspace-compat.so"

// landlockVersion returns 0 if the kernel has no Landlock or it is switched off.
func landlockVersion() int {
	version, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0
	}
	return min(int(version), newestLandlock)
}

// jail replaces this process with args, locked into the allowed paths for good, children included.
//
// The server and each job get a jail of their own, a job's inside the server's. The kernel lets a process
// trace or open only processes in its own jail or one inside it, so a job cannot take over the server
// although both run as agent.
func jail(server bool, configFile string, args []string) error {
	program, err := exec.LookPath(args[0])
	if err != nil {
		return err
	}
	// The restriction applies to one thread, and execve keeps the calling one.
	runtime.LockOSThread()
	// Without memory, the kernel ends the agent's processes before the owner's.
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("500"), 0)
	if !server {
		limit := unix.Rlimit{Cur: maxProcesses, Max: maxProcesses}
		if err := unix.Setrlimit(unix.RLIMIT_NPROC, &limit); err != nil {
			return fmt.Errorf("cannot limit the number of processes: %w", err)
		}
		if _, err := os.Stat(compatLibrary); err == nil && landlockVersion() < 3 {
			os.Setenv("LD_PRELOAD", compatLibrary)
		}
	}
	if err := landlock(server, configFile); err != nil {
		return err
	}
	return unix.Exec(program, args, os.Environ())
}

func landlock(server bool, configFile string) error {
	var handled uint64 = allAccess
	version := landlockVersion()
	switch version {
	case 0:
		return errors.New("this kernel cannot lock the agent out of your files: that needs Landlock, switched on, and Linux 5.13 or newer")
	case 1: // refuses to move or link a file into another directory, whatever the rules say
		handled &^= unix.LANDLOCK_ACCESS_FS_REFER | unix.LANDLOCK_ACCESS_FS_TRUNCATE
	case 2:
		handled &^= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	attr := unix.LandlockRulesetAttr{Handled_access_fs: handled}
	ruleset, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr.Handled_access_fs), 0)
	if errno != 0 {
		return fmt.Errorf("cannot create the Landlock rules: %w", errno)
	}
	defer unix.Close(int(ruleset))

	write := []string{agentFolder, tmpDir, "/dev"}
	if server {
		write = append(write, jobDir)
	}
	for _, path := range write {
		if err := allow(int(ruleset), path, handled); err != nil {
			return err
		}
	}
	for _, extra := range extraFolders() {
		access := handled
		if !extra.write {
			access &= readAccess
		}
		// A folder that is gone or was replaced by a link stays closed; the server says which ones are open.
		if fd, err := openFolder(extra.path, false); err == nil {
			err = allowOpen(int(ruleset), fd, extra.path, access)
			unix.Close(fd)
			if err != nil {
				return err
			}
		}
	}
	// Names in /etc may be listed, contents only as far as etcPaths goes.
	if err := allow(int(ruleset), "/etc", unix.LANDLOCK_ACCESS_FS_READ_DIR); err != nil {
		return err
	}
	etc, err := etcPaths("/etc", configFile)
	if err != nil {
		return err
	}
	for _, path := range append(etc, "/usr", "/bin", "/sbin", "/lib", "/lib64", "/opt", "/proc", "/sys") {
		if err := allow(int(ruleset), path, readAccess); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("cannot give up new privileges: %w", err)
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, ruleset, 0, 0); errno != 0 {
		return fmt.Errorf("cannot apply the Landlock rules: %w", errno)
	}
	if err := closeGaps(version); err != nil {
		return fmt.Errorf("cannot refuse the system calls that Landlock does not cover on this kernel: %w", err)
	}
	return nil
}

// etcPaths lists what is in dir (/etc) without the owner's configuration. Landlock cannot take a path
// back out of an allowed directory, and file modes alone do not protect the credentials there: on a
// folder mounted from macOS, every user counts as the owner of every file.
func etcPaths(dir, configFile string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if path == "/etc/workspace" || path == configFile || strings.HasPrefix(configFile, path+"/") {
			continue
		}
		paths = append(paths, path)
	}
	return paths, nil
}

func allow(ruleset int, path string, access uint64) error {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return &fs.PathError{Op: "open", Path: path, Err: err}
	}
	defer unix.Close(fd)
	return allowOpen(ruleset, fd, path, access)
}

func allowOpen(ruleset, fd int, path string, access uint64) error {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return &fs.PathError{Op: "stat", Path: path, Err: err}
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		access &= fileAccess
	}
	rule := unix.LandlockPathBeneathAttr{Allowed_access: access, Parent_fd: int32(fd)}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(ruleset), unix.LANDLOCK_RULE_PATH_BENEATH,
		uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return &fs.PathError{Op: "allow", Path: path, Err: errno}
	}
	return nil
}

// check runs inside the jail, before the server is switched on. It prints what the log should say about the
// extra folders and this kernel.
func check(configFile string) error {
	for _, path := range []string{configFile, "/workspace", "/home/dev", "/run/workspace"} {
		file, err := os.Open(path)
		if err == nil {
			file.Close()
			return fmt.Errorf("the agent could read %s", path)
		}
		if !errors.Is(err, fs.ErrPermission) && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	// The owner, a member of the group agent, can put settings there. In a folder that the owner created,
	// the agent's programs could not write.
	for _, dir := range []string{agentHome, agentHome + "/.config"} {
		if err := os.Mkdir(dir, 0o770); err == nil {
			_ = unix.Chmod(dir, 0o2770)
		} else if !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("the agent cannot use its folder: %w", err)
		}
	}
	file, err := os.CreateTemp(agentHome, ".check")
	if err != nil {
		return fmt.Errorf("the agent cannot use its folder: %w", err)
	}
	file.Close()
	for _, extra := range extraFolders() {
		if real, err := extra.try(); err != nil {
			fmt.Printf("%s leaves out %q: %v\n", extra.variable(), extra.path, err)
		} else if real != extra {
			fmt.Printf("%s opens %q only for reading: its permissions or its file system keep the agent from writing\n", extra.variable(), extra.path)
		}
	}
	if version := landlockVersion(); version < 3 {
		fmt.Printf("this kernel has version %d of Landlock; your files are as safe as with a newer one, but some programs of the agent fail (https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#older-kernels)\n", version)
	}
	return os.Remove(file.Name())
}
