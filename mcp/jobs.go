package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

type limits struct {
	log     int64         // output kept per job; a job that writes more is stopped
	running int           // jobs at the same time
	kept    int           // finished jobs that can still be read
	keptLog int64         // their output together
	grace   time.Duration // between asking a stopped job to end and killing it
}

var defaultLimits = limits{log: 50 << 20, running: 20, kept: 100, keptLog: 500 << 20, grace: 3 * time.Second}

type jobs struct {
	configFile string
	dir        string
	limits     limits

	mu          sync.Mutex
	prefix      string // differs after a restart, so that an old id never names a new job
	next        int
	list        []*job       // oldest first
	supervisors map[int]bool // direct children of the server that are not orphans, also those of write
}

type job struct {
	id      string
	command string
	started time.Time
	pid     int
	logPath string
	exited  chan struct{} // the command itself has ended
	done    chan struct{} // so has everything it started, and its output is complete

	mu         sync.Mutex
	size       int64
	cursor     int64
	result     *unix.WaitStatus // nil until reported, or if the supervisor died
	stopped    stopCause
	incomplete bool // some output could not be recorded
	ended      time.Time
}

func newJobs(configFile, dir string, limits limits) (*jobs, error) {
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		return nil, err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, path := range old {
		_ = os.RemoveAll(path)
	}
	return &jobs{configFile: configFile, dir: dir, limits: limits,
		prefix: fmt.Sprintf("%05x", time.Now().Unix()&0xfffff), supervisors: map[int]bool{}}, nil
}

func (js *jobs) start(command, cwd, input string, limit time.Duration) (*job, error) {
	js.mu.Lock()
	defer js.mu.Unlock()
	running := 0
	for _, j := range js.list {
		if j.running() {
			running++
		}
	}
	if running >= js.limits.running {
		return nil, fmt.Errorf("%d jobs are running, which is the limit; stop one first", running)
	}

	js.next++
	j := &job{id: fmt.Sprintf("%s-%d", js.prefix, js.next), command: command, started: time.Now(),
		exited: make(chan struct{}), done: make(chan struct{})}
	j.logPath = filepath.Join(js.dir, j.id)
	output, err := os.OpenFile(j.logPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	abandon := func(err error) (*job, error) {
		output.Close()
		os.Remove(j.logPath)
		return nil, err
	}
	outRead, outWrite, err := os.Pipe()
	if err != nil {
		return abandon(err)
	}
	defer outWrite.Close()
	reportRead, reportWrite, err := os.Pipe()
	if err != nil {
		outRead.Close()
		return abandon(err)
	}
	defer reportWrite.Close()

	cmd := exec.Command("/proc/self/exe", "supervise", js.configFile, command)
	cmd.Dir = cwd
	cmd.Stdout, cmd.Stderr = outWrite, outWrite
	cmd.ExtraFiles = []*os.File{reportWrite}
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
		cmd.WaitDelay = time.Second // a job may end without reading its input
	}
	if err := cmd.Start(); err != nil {
		outRead.Close()
		reportRead.Close()
		return abandon(explainCwd(cwd, err))
	}
	j.pid = cmd.Process.Pid
	js.supervisors[j.pid] = true
	js.list = append(js.list, j)

	copied := make(chan struct{})
	go func() {
		defer close(copied)
		js.copyOutput(j, output, outRead)
	}()
	go func() {
		var status unix.WaitStatus
		err := binary.Read(reportRead, binary.NativeEndian, &status)
		reportRead.Close()
		j.mu.Lock()
		if err == nil {
			j.result = &status
		}
		j.mu.Unlock()
		close(j.exited)
	}()
	timer := time.AfterFunc(limit, func() { js.stop(j, stopCause{"time_limit", fmt.Sprintf("time limit of %s", limit)}) })
	go func() {
		_ = cmd.Wait()
		timer.Stop()
		js.killOrphans(j.pid)
		// Nothing of the job is left, unless it handed its output to another job.
		_ = outRead.SetReadDeadline(time.Now().Add(time.Second))
		<-copied
		outRead.Close()
		<-j.exited
		j.mu.Lock()
		j.ended = time.Now()
		close(j.done)
		j.mu.Unlock()
		js.forgetOld()
	}()
	return j, nil
}

// explainCwd says why a command could not start in cwd, if that is the reason. The kernel reports a directory that the
// agent may not enter as if the program could not be run.
func explainCwd(cwd string, err error) error {
	info, statErr := os.Stat(cwd)
	switch {
	case errors.Is(statErr, fs.ErrNotExist):
		return fmt.Errorf("cwd %s does not exist", cwd)
	case statErr == nil && !info.IsDir():
		return fmt.Errorf("cwd %s is not a folder", cwd)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("you may not use %s as cwd; your folders are %s", cwd, strings.Join(allFolders(), ", "))
	}
	return err
}

func (js *jobs) copyOutput(j *job, output *os.File, from io.Reader) {
	defer output.Close()
	buffer := make([]byte, 64<<10)
	full := false
	for {
		n, err := from.Read(buffer)
		j.mu.Lock()
		keep := min(int64(n), js.limits.log-j.size)
		if keep > 0 {
			written, writeErr := output.Write(buffer[:keep])
			j.size += int64(written)
			if writeErr != nil {
				j.incomplete = true
			}
		}
		if keep < int64(n) || (err != nil && err != io.EOF) {
			j.incomplete = true
		}
		tooMuch := keep < int64(n) && !full
		full = full || tooMuch
		j.mu.Unlock()
		if tooMuch {
			go js.stop(j, stopCause{"output_limit", fmt.Sprintf("more than %d MB of output; send it to a file instead", js.limits.log>>20)})
		}
		if err != nil {
			return
		}
	}
}

// killOrphans ends what a job leaves behind when its supervisor is killed instead of ending by itself.
// The kernel then hands the job's processes to the server.
func (js *jobs) killOrphans(supervisor int) {
	js.mu.Lock() // no job may start meanwhile: a new child would look like an orphan
	defer js.mu.Unlock()
	delete(js.supervisors, supervisor)
	if err := killBelow(os.Getpid(), js.supervisors); err != nil {
		log.Print(err)
	}
	reapOrphans(os.Getpid(), js.supervisors)
}

type stopCause struct {
	code   string
	detail string
}

var byRequest = stopCause{"request", "by request"}

// stop ends a job and everything it started, and waits for that.
func (js *jobs) stop(j *job, reason stopCause) {
	if !j.running() {
		return // its process id may belong to something else by now
	}
	j.mu.Lock()
	if j.ended.IsZero() && j.stopped.code == "" {
		j.stopped = reason
	}
	j.mu.Unlock()
	for _, p := range descendants(processes(), j.pid, nil) {
		_ = unix.Kill(p.pid, unix.SIGTERM)
	}
	if j.wait(context.Background(), j.done, js.limits.grace) {
		return
	}
	if err := killBelow(j.pid, nil); err != nil {
		log.Printf("job %s: %v", j.id, err)
	}
	if !j.wait(context.Background(), j.done, 2*time.Second) {
		// The job froze its supervisor. Without it, killOrphans does the rest.
		_ = unix.Kill(j.pid, unix.SIGKILL)
		j.wait(context.Background(), j.done, 15*time.Second)
	}
}

func (js *jobs) forgetOld() {
	js.mu.Lock()
	defer js.mu.Unlock()
	var kept []*job
	count, size := 0, int64(0)
	for i := len(js.list) - 1; i >= 0; i-- {
		j := js.list[i]
		if !j.running() {
			count++
			size += j.size
			if count > js.limits.kept || size > js.limits.keptLog {
				os.Remove(j.logPath)
				continue
			}
		}
		kept = append([]*job{j}, kept...)
	}
	js.list = kept
}

func (js *jobs) find(id string) (*job, error) {
	js.mu.Lock()
	defer js.mu.Unlock()
	for _, j := range js.list {
		if j.id == id {
			return j, nil
		}
	}
	return nil, fmt.Errorf("there is no job %q; a restart of the server ends all jobs, and old ones are forgotten", id)
}

func (js *jobs) all() []*job {
	js.mu.Lock()
	defer js.mu.Unlock()
	return append([]*job(nil), js.list...)
}

func (j *job) running() bool {
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

func (j *job) wait(ctx context.Context, event <-chan struct{}, timeout time.Duration) bool {
	select {
	case <-event:
		return true
	default:
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-event:
		return true
	case <-timer.C:
	case <-ctx.Done():
	}
	return false
}
