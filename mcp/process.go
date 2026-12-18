package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// supervise runs one job. Processes that detach from their parent become children of the supervisor
// instead of leaving the job, so the job lasts until all of them have ended, and stopping it finds them all.
// It reports the end of the command itself on file descriptor 3.
func supervise(configFile, command string) error {
	report := os.NewFile(3, "report")
	unix.CloseOnExec(3)
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		return err
	}
	unix.Umask(0o002) // the owner, a member of the group agent, can edit what the agent writes
	// A login shell sets up the PATH for the tools of the image.
	cmd := exec.Command("/proc/self/exe", "jail", "job", configFile, "/bin/bash", "-lc", command)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	for {
		var status unix.WaitStatus
		pid, err := unix.Wait4(-1, &status, 0, nil)
		switch {
		case err == unix.EINTR:
		case err == unix.ECHILD:
			return nil
		case err != nil:
			return err
		case pid == cmd.Process.Pid && status.Signaled():
			fmt.Fprintf(report, "ended by signal %d (%s)", status.Signal(), unix.SignalName(status.Signal()))
			report.Close()
		case pid == cmd.Process.Pid:
			fmt.Fprintf(report, "exit code %d", status.ExitStatus())
			report.Close()
		}
	}
}

type process struct {
	pid, parent int
	state       byte
}

func processes() []process {
	entries, _ := filepath.Glob("/proc/[0-9]*/stat")
	var all []process
	for _, entry := range entries {
		data, err := os.ReadFile(entry)
		if err != nil {
			continue // it has ended
		}
		// The name, in parentheses, may contain anything.
		fields := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
		if len(fields) < 2 {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(entry)))
		parent, _ := strconv.Atoi(fields[1])
		all = append(all, process{pid, parent, fields[0][0]})
	}
	return all
}

// descendants returns the running processes below root, skipping the children of root in except.
func descendants(all []process, root int, except map[int]bool) []process {
	children := map[int][]process{}
	for _, p := range all {
		children[p.parent] = append(children[p.parent], p)
	}
	var found []process
	queue := []int{root}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, child := range children[pid] {
			if pid == root && except[child.pid] {
				continue
			}
			queue = append(queue, child.pid)
			if child.state != 'Z' && child.state != 'X' {
				found = append(found, child)
			}
		}
	}
	return found
}

// killBelow ends every process below root. It freezes them first, because a process that keeps forking
// would otherwise escape between looking and killing.
func killBelow(root int, except map[int]bool) error {
	frozen := map[int]bool{}
	for range 100 {
		again := false
		for _, p := range descendants(processes(), root, except) {
			if !frozen[p.pid] {
				frozen[p.pid], again = true, true
				_ = unix.Kill(p.pid, unix.SIGSTOP)
			}
		}
		if !again {
			break
		}
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		left := descendants(processes(), root, except)
		if len(left) == 0 {
			return nil
		}
		for _, p := range left {
			_ = unix.Kill(p.pid, unix.SIGKILL)
		}
	}
	return errors.New("some processes could not be stopped")
}

// reapOrphans collects ended children that are not in except.
func reapOrphans(root int, except map[int]bool) {
	for _, p := range processes() {
		if p.parent == root && p.state == 'Z' && !except[p.pid] {
			_, _ = unix.Wait4(p.pid, nil, unix.WNOHANG, nil)
		}
	}
}
