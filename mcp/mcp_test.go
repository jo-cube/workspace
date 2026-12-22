package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sys/unix"
)

const testToken = "0123456789abcdefghijklmnopqrstuvwxyz"

// The server starts itself again for every job; in a test, that is the test binary.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && (os.Args[1] == "jail" || os.Args[1] == "supervise") {
		main()
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "old-jail" {
		newestLandlock = 1
		compatLibrary = os.Getenv("COMPAT_LIBRARY")
		fmt.Println(jail(false, "/etc/workspace/config.env", os.Args[2:]))
		os.Exit(1)
	}
	if len(os.Args) > 1 && os.Args[1] == "keyctl" {
		_, err := unix.KeyctlInt(unix.KEYCTL_GET_KEYRING_ID, unix.KEY_SPEC_SESSION_KEYRING, 0, 0, 0)
		fmt.Print(err)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "empty" {
		emptyFile(os.Args[2], os.Args[3])
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func testServer(t *testing.T, js *jobs) *httptest.Server {
	hash := sha256.Sum256([]byte(testToken))
	server := httptest.NewServer(guard(hash[:], mcpHandler(js, newTransfers(nil, t.TempDir(), defaultTransferLimits))))
	t.Cleanup(server.Close)
	return server
}

func TestGuard(t *testing.T) {
	server := testServer(t, &jobs{})
	ask := func(header ...string) int {
		request, _ := http.NewRequest("POST", server.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json, text/event-stream")
		for i := 0; i < len(header); i += 2 {
			request.Header.Set(header[i], header[i+1])
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	right := []string{"Authorization", "Bearer " + testToken}
	for name, test := range map[string]struct {
		header []string
		status int
	}{
		"right token":    {right, 200},
		"no token":       {nil, 401},
		"wrong token":    {[]string{"Authorization", "Bearer " + testToken + "x"}, 401},
		"other scheme":   {[]string{"Authorization", "Basic " + testToken}, 401},
		"foreign origin": {append(right, "Origin", "https://evil.example"), 403},
		"opaque origin":  {append(right, "Origin", "null"), 403},
		"own origin":     {append(right, "Origin", server.URL), 200},
	} {
		if got := ask(test.header...); got != test.status {
			t.Errorf("%s: got %d, want %d", name, got, test.status)
		}
	}
	for range 20 {
		ask()
	}
	if got := ask(); got != 429 {
		t.Errorf("many failed logins: got %d, want 429", got)
	}
	if got := ask(right...); got != 200 {
		t.Errorf("right token during an attack: got %d, want 200", got)
	}
}

func TestBucketRefills(t *testing.T) {
	b := &bucket{tokens: 1, max: 1, every: time.Second}
	start := time.Now()
	for i, want := range []bool{true, false, false} {
		if got, _ := b.take(start); got != want {
			t.Fatalf("try %d: got %t", i, got)
		}
	}
	if allowed, missed := b.take(start.Add(time.Second)); !allowed || missed != 2 {
		t.Fatalf("after a second: allowed=%t missed=%d", allowed, missed)
	}
}

func TestEtcPathsLeavesOutTheConfiguration(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"enterprise/app", "ssl"} {
		if err := os.MkdirAll(filepath.Join(dir, path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "app.env"), nil, 0o600)
	os.WriteFile(filepath.Join(dir, "passwd"), nil, 0o644)
	for config, want := range map[string][]string{
		"app.env":                   {"enterprise", "passwd", "ssl"},
		"enterprise/app/config.env": {"app.env", "passwd", "ssl"},
	} {
		var got []string
		paths, err := etcPaths(dir, filepath.Join(dir, config))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			got = append(got, filepath.Base(path))
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", config, got, want)
		}
	}
}

func TestWriteFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "file")
	text := func(s string) *string { return &s }
	for _, step := range []struct {
		in      writeInput
		content string
		fails   bool
	}{
		{writeInput{Content: text("one two two")}, "one two two", false},
		{writeInput{OldText: "one", NewText: "1"}, "1 two two", false},
		{writeInput{OldText: "two", NewText: "2"}, "1 two two", true},
		{writeInput{OldText: "three", NewText: "3"}, "1 two two", true},
		{writeInput{}, "1 two two", true},
		{writeInput{Content: text(""), OldText: "1"}, "1 two two", true},
		{writeInput{Content: text("")}, "", false},
	} {
		_, err := writeFile(path, step.in)
		got, _ := os.ReadFile(path)
		if (err != nil) != step.fails || string(got) != step.content {
			t.Errorf("%+v: got %q, error %v", step.in, got, err)
		}
	}
}

func TestRecordHidesTheToken(t *testing.T) {
	var out strings.Builder
	defer captureLog(&out)()
	req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"Authorization": {"Bearer " + testToken}}}}
	record(req, "run %q", "echo "+testToken+"\nmcp: forged line")
	if strings.Contains(out.String(), testToken) || strings.Count(out.String(), "\n") != 1 {
		t.Errorf("got %q", out.String())
	}
}

func captureLog(to *strings.Builder) (restore func()) {
	log.SetOutput(to)
	return func() { log.SetOutput(os.Stderr) }
}

func TestGuideList(t *testing.T) {
	dir := t.TempDir()
	// Use the metadata of a root-owned overlay without requiring root to run the test.
	guide := func(name string, uid uint32, mode os.FileMode) os.DirEntry {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, make([]byte, 1500), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		info.Sys().(*syscall.Stat_t).Uid = uid
		return fs.FileInfoToDirEntry(info)
	}
	var out strings.Builder
	defer captureLog(&out)()
	good := guide("local.md", 0, 0o644)
	if hint := guideList([]os.DirEntry{good}); !strings.Contains(hint, "local.md") || out.Len() != 0 {
		t.Errorf("hint %q, log %q", hint, out.String())
	}
	hint := guideList([]os.DirEntry{
		guide("odd\nline.md", 0, 0o644),
		guide("owner.md", 1000, 0o644),
		guide("writable.md", 0, 0o664),
		guide("private.md", 0, 0o600),
	})
	if hint != "" || strings.Count(out.String(), "\n") != 4 {
		t.Errorf("hint %q, log %q", hint, out.String())
	}
	for _, warning := range []string{
		`"odd\nline.md": invalid name`,
		`"owner.md": not owned by root`,
		`"writable.md": writable by group or others`,
		`"private.md": not readable by everyone`,
	} {
		if !strings.Contains(out.String(), warning) {
			t.Errorf("missing %q in %q", warning, out.String())
		}
	}
}

// Jobs need the directories of the image and a kernel with Landlock.
func TestJobs(t *testing.T) {
	for _, dir := range []string{agentFolder, tmpDir, jobDir} {
		if _, err := os.Stat(dir); err != nil {
			t.Skip(err)
		}
	}
	small := limits{log: 1 << 20, running: 3, kept: 2, keptLog: 1 << 30, grace: 200 * time.Millisecond}
	js, err := newJobs("/etc/workspace/config.env", t.TempDir(), small)
	if err != nil {
		t.Fatal(err)
	}
	start := func(command, input string, limit time.Duration) *job {
		t.Helper()
		j, err := js.start(command, agentFolder, input, limit)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	session := connect(t, testServer(t, js), "2025-11-25", "structured")
	expect := func(j *job, within time.Duration, state, output, reason string) map[string]any {
		t.Helper()
		if !j.wait(context.Background(), j.done, within) {
			t.Fatalf("%q still runs", j.command)
		}
		text, data := jobCall(t, session, "output", map[string]any{"job": j.id, "offset": 0})
		status := data["job"].(map[string]any)
		if !strings.Contains(text, state) || !strings.Contains(text, output) || status["id"] != j.id || status["elapsed_ms"] == nil {
			t.Errorf("%q: %v\n%s", j.command, status, shorten(text, 500))
		}
		// Of these commands, only the one that reaches the output limit loses some.
		if lost := reason == "output_limit"; strings.Contains(text, " bytes of output, more was lost)") != lost || (status["output_incomplete"] == true) != lost {
			t.Errorf("%q: %v\n%s", j.command, status, shorten(text, 500))
		}
		if reason == "" {
			if status["state"] != "finished" || status["stop_reason"] != nil {
				t.Error(status)
			}
		} else if status["state"] != "stopped" || status["stop_reason"] != reason {
			t.Error(status)
		}
		if left := descendants(processes(), os.Getpid(), nil); len(left) != 0 {
			t.Errorf("%q left processes: %v", j.command, left)
		}
		return status
	}

	failed := expect(start("cat; echo err >&2; exit 3", "some input", time.Minute), 5*time.Second, "exit code 3", "some inputerr", "")
	if failed["exit_code"] != json.Number("3") || failed["signal"] != nil {
		t.Error(failed)
	}
	killed := expect(start("kill -9 $$", "", time.Minute), 5*time.Second, "ended by signal 9 (SIGKILL)", "", "")
	if killed["signal"] != json.Number("9") || killed["exit_code"] != nil {
		t.Error(killed)
	}

	detached := start("setsid sh -c 'sleep 60 & sleep 60' & disown; echo started", "", time.Minute)
	if !detached.wait(context.Background(), detached.exited, 5*time.Second) || detached.wait(context.Background(), detached.done, 300*time.Millisecond) {
		t.Error("a detached process must keep the job")
	}
	args := map[string]any{"job": detached.id}
	text, data := jobCall(t, session, "output", args)
	status := data["job"].(map[string]any)
	if status["state"] != "running" || status["exit_code"] != json.Number("0") || !strings.Contains(text, "processes it started still run") {
		t.Error(text, status)
	}
	_, stopped := jobCall(t, session, "stop", args)
	if stopped["job"].(map[string]any)["stop_reason"] != "request" {
		t.Error(stopped)
	}
	expect(detached, time.Second, "stopped: by request", "started", "request")

	expect(start("trap '' TERM; while :; do setsid sleep 60 & sleep 0.01; done", "", time.Second), 15*time.Second, "time limit of 1s", "", "time_limit")
	expect(start("yes", "", time.Minute), 15*time.Second, "more than 1 MB of output", "y\ny\n", "output_limit")
	// A job runs as the same user as its supervisor, so it can kill or freeze it.
	lost := expect(start("setsid sleep 60 & kill -9 $PPID; sleep 60", "", time.Minute), 15*time.Second, "ended without an exit code", "", "")
	if lost["exit_code"] != nil || lost["signal"] != nil {
		t.Error(lost)
	}
	expect(start("setsid sleep 60 & kill -STOP $PPID; sleep 60", "", time.Second), 20*time.Second, "time limit of 1s", "", "time_limit")

	// A cancelled call stops waiting. Its command continues to completion.
	ctx, cancel := context.WithCancel(t.Context())
	cancelled := make(chan error, 1)
	go func() {
		_, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "run", Arguments: map[string]any{"command": "sleep 0.5; echo survived"}})
		cancelled <- err
	}()
	defer cancel()
	var pending *job
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		list := js.all()
		last := list[len(list)-1]
		if last.command == "sleep 0.5; echo survived" {
			pending = last
			break
		}
	}
	cancel()
	if err := <-cancelled; err == nil || pending == nil {
		t.Fatalf("cancelled run: %v", err)
	}
	expect(pending, 5*time.Second, "exit code 0", "survived", "")

	if got := len(js.all()); got > small.kept+1 {
		t.Errorf("%d jobs remembered", got)
	}
	for range small.running {
		defer js.stop(start("sleep 60", "", time.Minute), byRequest)
	}
	if _, err := js.start("true", agentFolder, "", time.Minute); err == nil {
		t.Error("more jobs than allowed")
	}
}

func TestExplainCwd(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	refused := &os.PathError{Op: "fork/exec", Path: "/proc/self/exe", Err: unix.EACCES}
	other := &os.PathError{Op: "fork/exec", Path: "/proc/self/exe", Err: unix.EAGAIN}
	for _, c := range []struct {
		cwd  string
		err  error
		want string
	}{
		{dir + "/missing", refused, "does not exist"},
		{file, refused, "is not a folder"},
		{dir, refused, "your folders are " + agentFolder},
		{dir, other, other.Error()},
	} {
		if got := explainCwd(c.cwd, c.err).Error(); !strings.Contains(got, c.want) {
			t.Errorf("%s, %v: %q", c.cwd, c.err, got)
		}
	}
}

// emptyFile tries, inside a jail, every way to empty the file outside, and what must still work on the file own.
func emptyFile(outside, own string) {
	show := func(name string, errno error) { fmt.Printf("%s: %v\n", name, errno) }
	path := func(p string) uintptr {
		b, _ := unix.BytePtrFromString(p)
		return uintptr(unsafe.Pointer(b))
	}
	open := func(call openCall, file string, flags int) error {
		args := [3]uintptr{path(file), uintptr(flags)}
		if call.flags == 2 {
			cwd := unix.AT_FDCWD
			args = [3]uintptr{uintptr(cwd), path(file), uintptr(flags)}
		}
		fd, _, errno := unix.Syscall6(uintptr(call.call), args[0], args[1], args[2], 0, 0, 0)
		if errno != 0 {
			return errno
		}
		return unix.Close(int(fd))
	}
	show("truncate", unix.Truncate(outside, 0))
	for _, call := range openCalls {
		for access := range 4 {
			show(fmt.Sprintf("open outside %d/%d", call.flags, access), open(call, outside, access|unix.O_TRUNC))
			show(fmt.Sprintf("open own %d/%d", call.flags, access), open(call, own, access|unix.O_TRUNC))
		}
	}
	_, err := unix.Openat2(unix.AT_FDCWD, outside, &unix.OpenHow{Flags: unix.O_ACCMODE | unix.O_TRUNC})
	show("openat2", err)
	var params [120]byte
	_, _, errno := unix.Syscall(unix.SYS_IO_URING_SETUP, 1, uintptr(unsafe.Pointer(&params)), 0)
	show("io_uring", errno)
	_, _, errno = unix.Syscall(unix.SYS_TRUNCATE|1<<30, path(outside), 0, 0)
	show("x32", errno)
	_, err = unix.KeyctlInt(unix.KEYCTL_SESSION_TO_PARENT, 0, 0, 0, 0)
	show("keyctl", err)
	show("move", unix.Rename(own, filepath.Join(agentHome, "moved")))
}

// The jail must hold on a kernel with the first version of Landlock too. This kernel is newer, so the jail
// only asks for the rights of that version.
func TestOldLandlock(t *testing.T) {
	for _, dir := range []string{agentFolder, tmpDir} {
		if _, err := os.Stat(dir); err != nil {
			t.Skip(err)
		}
	}
	dir, err := os.MkdirTemp(agentFolder, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.MkdirAll(agentHome, 0o700); err != nil {
		t.Fatal(err)
	}
	outside, own, program := filepath.Join(t.TempDir(), "outside"), filepath.Join(dir, "own"), filepath.Join(dir, "program")
	self, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{outside: []byte("data"), own: []byte("data"), program: self} {
		if err := os.WriteFile(path, data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command("/proc/self/exe", "old-jail", program, "empty", outside, own).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := fmt.Sprintf("truncate: %v\n", unix.EACCES)
	for _, call := range openCalls {
		for access := range 4 {
			var allowed error
			if access == unix.O_RDONLY || access == unix.O_ACCMODE {
				allowed = unix.EACCES
			}
			want += fmt.Sprintf("open outside %d/%d: %v\nopen own %d/%d: %v\n",
				call.flags, access, unix.EACCES, call.flags, access, allowed)
		}
	}
	want += fmt.Sprintf("openat2: %v\nio_uring: %v\nx32: %v\nkeyctl: %v\nmove: %v\n",
		unix.ENOSYS, unix.ENOSYS, unix.ENOSYS, unix.EPERM, unix.EXDEV)
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	if data, _ := os.ReadFile(outside); string(data) != "data" {
		t.Errorf("the file outside now has %q", data)
	}

	if runtime.GOARCH != "amd64" {
		return
	}
	source := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(source, []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", program, source)
	build.Env = append(os.Environ(), "GOARCH=386", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := exec.Command(program).Run(); err != nil {
		t.Skipf("this machine runs no 32-bit programs: %v", err)
	}
	err = exec.Command("/proc/self/exe", "old-jail", program).Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != unix.SIGSYS {
		t.Errorf("a 32-bit program: %v", err)
	}
}

// What compat.c does for the programs of the agent, in the jail of an old kernel.
const compatScript = `
import ctypes, errno, os, struct, sys
libc = ctypes.CDLL(None, use_errno=True)

def fails(error, call, *args):
    try:
        call(*args)
    except OSError as e:
        assert e.errno == error, (call, args, e)
    else:
        raise AssertionError((call, args))

def beneath(path, flags=os.O_RDONLY, mode=0):
    how = struct.pack("QQQ", flags, mode, 8)
    fd = libc.openat2(-100, path.encode(), how, len(how))
    if fd < 0:
        raise OSError(ctypes.get_errno(), path)
    os.close(fd)

os.makedirs("a/tree/sub"); os.makedirs("b/full")
open("a/file", "w").write("data"); os.chmod("a/file", 0o640); os.utime("a/file", (5, 5))
open("b/file", "w").write("old"); open("b/full/x", "w").close()
os.rename("a/file", "b/file")
info = os.stat("b/file")
assert open("b/file").read() == "data" and info.st_mode & 0o777 == 0o640 and info.st_mtime == 5
assert not os.path.exists("a/file")

open("a/tree/sub/file", "w").write("deep"); os.symlink("nowhere", "a/tree/link"); os.chmod("a/tree/sub", 0o555)
fails(errno.ENOTEMPTY, os.rename, "a/tree", "b/full")
fails(errno.EINVAL, os.rename, "a", "a/tree/a")
fails(errno.EACCES, os.rename, "b/file", sys.argv[1] + ".new")
fails(errno.EXDEV, os.link, "b/file", "a/file")
assert libc.renameat2(-100, b"a/tree", -100, b"b/file", 1) == -1 and ctypes.get_errno() == errno.EEXIST
os.rename("a/tree", "b/tree/")
os.makedirs("fixed/tree"); open("fixed/file", "w").write("theirs"); os.chmod("fixed", 0o555)
for folder in "fixed", sys.argv[2]:  # nothing may be removed there: by its mode, and as a folder open for reading
    for name in "file", "tree":
        fails(errno.EACCES, os.rename, folder + "/" + name, "b/" + name)
        fails(errno.EACCES, os.rename, folder + "/" + name, "a/" + name)
    assert sorted(os.listdir(folder)) == ["file", "tree"]
os.chmod("fixed", 0o755)
assert open("b/file").read() == "data" and os.listdir("a") == [] and sorted(os.listdir("b")) == ["file", "full", "tree"]
assert open("b/tree/sub/file").read() == "deep" and os.readlink("b/tree/link") == "nowhere"
assert os.stat("b/tree/sub").st_mode & 0o777 == 0o555
assert os.listdir("a") == [] and sorted(os.listdir("b")) == ["file", "full", "tree"]

os.truncate("b/file", 2)
assert open("b/file").read() == "da"
fails(errno.EACCES, os.truncate, sys.argv[1], 0)

os.symlink("full", "b/in"); os.symlink("../../..", "b/out"); os.symlink("/etc", "b/etc"); os.symlink("loop", "b/loop")
for path in "b/file", "b/in/x", "b/in/../file", "b/full/", "./b//file":
    beneath(path)
beneath("b/in/new", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
assert os.path.exists("b/full/new")
for path in "../x", "b/../../x", "b/out/x", "b/etc/passwd", "b/etc", "/etc/passwd":
    fails(errno.EXDEV, beneath, path)
fails(errno.ELOOP, beneath, "b/loop")
fails(errno.ELOOP, beneath, "b/in", os.O_RDONLY | os.O_NOFOLLOW)
fails(errno.ENOENT, beneath, "b/missing")
`

func TestCompatLibrary(t *testing.T) {
	if _, err := os.Stat(agentFolder); err != nil {
		t.Skip(err)
	}
	dir, err := os.MkdirTemp(agentFolder, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	library, outside := filepath.Join(dir, "compat.so"), filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("data"), 0o666); err != nil {
		t.Fatal(err)
	}
	readOnly := t.TempDir()
	if err := os.Mkdir(filepath.Join(readOnly, "tree"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(readOnly, "file"), []byte("theirs"), 0o666); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("gcc", "-shared", "-fPIC", "-Wall", "-Wextra", "-Werror", "-o", library, "compat/compat.c")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	run := exec.Command("/proc/self/exe", "old-jail", "python3", "-c", compatScript, outside, readOnly)
	run.Dir = dir
	run.Env = append(os.Environ(), "COMPAT_LIBRARY="+library, readVariable+"="+readOnly)
	if out, err := run.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if data, _ := os.ReadFile(outside); string(data) != "data" {
		t.Errorf("the file outside now has %q", data)
	}
}

func TestRefuseFolder(t *testing.T) {
	table := filepath.Join(t.TempDir(), "mountinfo")
	// One volume has the home directory and two more folders; one host directory has the workspace and the configuration.
	os.WriteFile(table, []byte(`1 0 0:30 / / rw - overlay overlay rw
2 1 8:1 /volume/home /home/dev rw - ext4 /dev/sda rw
3 1 8:1 /volume/home/sub /usr/share rw - ext4 /dev/sda rw
4 1 8:1 /volume /usr/lib rw - ext4 /dev/sda rw
5 1 8:1 /volume/disk /usr/bin rw - ext4 /dev/sda rw
6 1 0:40 /repo/workspace /workspace rw - virtiofs host rw
7 1 0:40 /repo/config /etc/workspace ro - virtiofs host ro
8 1 0:40 /repo /usr/local rw - virtiofs host rw
9 1 0:40 /repo/workspace/project /usr/sbin rw - virtiofs host rw
10 1 0:50 / /usr/my\040disk rw - tmpfs tmpfs rw
`), 0o600)
	mounts, err := readMounts(table)
	if err != nil {
		t.Fatal(err)
	}
	if got := placesOf(mounts, "/usr/my disk/a"); got[0] != (place{"0:50", "/a"}) {
		t.Errorf("wrong place %v", got)
	}
	// These paths exist everywhere, and here stand for folders that the owner names.
	defer func(list []string) { closed = list }(closed)
	closed = []string{"/home/dev", "/etc/workspace"}
	const config = "/etc/workspace/config.env"
	for _, test := range []struct {
		path        string
		read, write bool
	}{
		{"/", false, false},
		{"/home", false, false},
		{"/usr/share", false, false}, // in the home directory
		{"/usr/lib", false, false},   // contains the home directory
		{"/usr/bin", true, true},     // next to it
		{"/usr", false, false},       // has such mounts inside
		{"/usr/local", false, false}, // contains the workspace and the configuration
		{"/usr/sbin", true, false},   // a project
		{"/opt", true, true},
		{"opt", false, false},
		{"/missing", false, false},
		{"/etc/passwd", false, false},
		{"/proc/self", false, false}, // a link
	} {
		for _, write := range []bool{false, true} {
			want := test.read
			if write {
				want = test.write
			}
			if err := refuseFolder(mounts, folder{test.path, write}, config); (err == nil) != want {
				t.Errorf("%s, write %t: %v", test.path, write, err)
			}
		}
	}
}

// runFilter does what the kernel does with a filter and one system call.
func runFilter(t *testing.T, filter []unix.SockFilter, processor, call uint32) uint32 {
	t.Helper()
	var value uint32
	for i := 0; i < len(filter); i++ {
		jump := func(yes bool) {
			if yes {
				i += int(filter[i].Jt)
			} else {
				i += int(filter[i].Jf)
			}
		}
		switch step := filter[i]; step.Code {
		case load:
			value = map[uint32]uint32{number: call, arch: processor}[step.K]
		case and:
			value &= step.K
		case equal:
			jump(value == step.K)
		case above:
			jump(value > step.K)
		case end:
			return step.K
		default:
			t.Fatalf("unknown instruction %+v", step)
		}
	}
	t.Fatal("the filter has no end")
	return 0
}

// keyctl is refused on every kernel and for every kind of program. On a new kernel, all else stays allowed.
func TestKeyctlIsRefused(t *testing.T) {
	const i386, arm = unix.AUDIT_ARCH_I386, unix.AUDIT_ARCH_ARM
	other := map[uint32]uint32{unix.AUDIT_ARCH_X86_64: i386, unix.AUDIT_ARCH_AARCH64: arm}[nativeArch]
	refused := uint32(fail | uint32(unix.EPERM))
	for _, test := range []struct{ processor, call, want uint32 }{
		{nativeArch, unix.SYS_KEYCTL, refused},
		{nativeArch, unix.SYS_KEYCTL | 1<<30, refused},
		{other, keyctl32, refused},
		{nativeArch, keyctl32, unix.SECCOMP_RET_ALLOW},
		{other, unix.SYS_KEYCTL, unix.SECCOMP_RET_ALLOW},
		{nativeArch, unix.SYS_OPENAT2, unix.SECCOMP_RET_ALLOW},
		{nativeArch, unix.SYS_TRUNCATE, unix.SECCOMP_RET_ALLOW},
	} {
		if got := runFilter(t, keyctlFilter(), test.processor, test.call); got != test.want {
			t.Errorf("system call %d of processor %#x: got %#x, want %#x", test.call, test.processor, got, test.want)
		}
	}

	if _, err := os.Stat(agentFolder); err != nil {
		t.Skip(err)
	}
	self, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(agentFolder, "keyctl.test")
	defer os.Remove(program)
	if err := os.WriteFile(program, self, 0o700); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/proc/self/exe", "jail", "job", "/etc/workspace/config.env", program, "keyctl").CombinedOutput()
	if err != nil || string(out) != unix.EPERM.Error() {
		t.Errorf("got %q, %v", out, err)
	}
}

type withToken struct{ results string }

func (h withToken) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+testToken)
	if h.results != "" {
		r.Header.Set("Workspace-Results", h.results)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, server *httptest.Server, version, results string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: server.URL, HTTPClient: &http.Client{Transport: withToken{results}},
	}, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func jobCall(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) (string, map[string]any) {
	t.Helper()
	result := callTool(t, session, name, args)
	data, ok := result.StructuredContent.(map[string]any)
	if !ok || result.IsError || len(result.Content) != 1 {
		t.Fatalf("%s: expected text and a structured result, got %+v", name, result)
	}
	return result.Content[0].(*mcp.TextContent).Text, data
}

// Clients of the current protocol revision and of those with the initialize handshake must both work.
func TestProtocolRevisions(t *testing.T) {
	server := testServer(t, &jobs{})
	for _, version := range []string{"2025-06-18", "2025-11-25", "2026-07-28"} {
		for _, header := range []string{"", "structured", "unknown"} {
			t.Run(version+"/"+header, func(t *testing.T) {
				session := connect(t, server, version, header)
				tools, err := session.ListTools(t.Context(), nil)
				if err != nil {
					t.Fatal(err)
				}
				var names []string
				for _, tool := range tools.Tools {
					names = append(names, tool.Name)
					jobTool := tool.Name == "run" || tool.Name == "output" || tool.Name == "stop"
					if (tool.OutputSchema != nil) != (jobTool && header == "structured") {
						t.Errorf("%s: wrong output schema presence", tool.Name)
					}
				}
				if got := fmt.Sprint(names); got != "[download output run stop upload write]" {
					t.Errorf("tools %s", got)
				}
				if got := session.InitializeResult(); got.ProtocolVersion != version || !strings.Contains(got.Instructions, agentFolder) {
					t.Errorf("negotiated %s", got.ProtocolVersion)
				}
				if got := session.InitializeResult().ServerInfo; got == nil || got.Version != "dev" {
					t.Errorf("server info without a build version: %+v", got)
				}
				list := callTool(t, session, "output", map[string]any{})
				if list.IsError || list.Content[0].(*mcp.TextContent).Text != "No jobs." {
					t.Error(list)
				}
				if header == "structured" {
					if !reflect.DeepEqual(list.StructuredContent, map[string]any{"jobs": []any{}}) {
						t.Error("empty list", list.StructuredContent)
					}
				} else if list.StructuredContent != nil {
					t.Error("unexpected structure", list)
				}
				failed := callTool(t, session, "run", map[string]any{"command": " "})
				if !failed.IsError || failed.StructuredContent != nil || failed.Content[0].(*mcp.TextContent).Text != "command is empty" {
					t.Error(failed)
				}
			})
		}
	}
	t.Run("shorter waits", func(t *testing.T) {
		t.Setenv("MCP_MAX_WAIT_SECONDS", "20")
		session := connect(t, testServer(t, &jobs{}), "2025-11-25", "")
		if got := session.InitializeResult().Instructions; !strings.Contains(got, "20 s") {
			t.Error(got)
		}
		tools, err := session.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools.Tools {
			if tool.Name != "run" && tool.Name != "output" {
				continue
			}
			want := "0 to 20. Default: 20."
			if tool.Name == "run" {
				// A client may show either one alone, or just the first sentence.
				for _, text := range []string{session.InitializeResult().Instructions, tool.Description} {
					first, _, _ := strings.Cut(text, ".")
					for _, fact := range []string{agentFolder, "no root", "$TMPDIR", "/tmp"} {
						if !strings.Contains(first, fact) {
							t.Errorf("missing %q in %q", fact, first)
						}
					}
					if !strings.Contains(text, "offset=0") {
						t.Errorf("missing recovery after a lost reply: %s", text)
					}
				}
			}
			if tool.Name == "output" {
				want = "0 to 20. Default: 0."
				if !strings.Contains(tool.Description, "shared") {
					t.Error(tool.Description)
				}
			}
			b, _ := json.Marshal(tool.InputSchema)
			if !strings.Contains(string(b), want) {
				t.Errorf("%s: %s", tool.Name, b)
			}
		}
	})
}

func TestInstructions(t *testing.T) {
	// A program in the agent's home must not advertise a tool in the image.
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	before := instructions(1)
	if err := os.WriteFile(filepath.Join(dir, "cargo"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := instructions(1); got != before || strings.Contains(got, "cargo") || strings.Contains(got, "uv tool install") {
		t.Errorf("advertised a missing tool: %s", got)
	}

	version := newestLandlock
	t.Cleanup(func() { newestLandlock = version })
	for _, v := range []int{3, 2, 1} {
		newestLandlock = v
		got := instructions(1)
		if strings.Contains(got, "openat2") != (landlockVersion() < 3) ||
			strings.Contains(got, "cross-directory") != (landlockVersion() == 1) {
			t.Errorf("Landlock %d: %s", landlockVersion(), got)
		}
	}
}

func TestWaitTime(t *testing.T) {
	for seconds, want := range map[int]int{math.MinInt: 0, -1: 0, 0: 0, 1: 1, 20: 20, 50: 20, math.MaxInt: 20} {
		if got := waitTime(seconds, 20); got != time.Duration(want)*time.Second {
			t.Errorf("%d: got %s, want %ds", seconds, got, want)
		}
	}
}

func TestJobPages(t *testing.T) {
	if _, err := os.Stat(agentFolder); err != nil {
		t.Skip(err)
	}
	// A login shell can print a warning if the caller's profile is outside the jail.
	dir, err := os.MkdirTemp(tmpDir, "logs-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("HOME", dir)
	js, err := newJobs("/etc/workspace/config.env", t.TempDir(), defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	server := testServer(t, js)
	session := connect(t, server, "2026-07-28", "structured")
	_, empty := jobCall(t, session, "run", map[string]any{"command": "true"})
	if !reflect.DeepEqual(empty["chunks"], []any{}) || empty["next_offset"] != json.Number("0") {
		t.Error(empty)
	}
	text, read := jobCall(t, session, "run", map[string]any{"command": "printf '%060000d' 0"})
	status := read["job"].(map[string]any)
	id := status["id"].(string)
	if !strings.Contains(text, "36000 bytes left out") || status["output_bytes"] != json.Number("60000") || read["next_offset"] != json.Number("8000") {
		t.Fatal(status)
	}
	chunks := read["chunks"].([]any)
	chunk := func(item any, start, end int) {
		t.Helper()
		c := item.(map[string]any)
		if c["start"] != json.Number(fmt.Sprint(start)) || c["end"] != json.Number(fmt.Sprint(end)) || c["text"] != strings.Repeat("0", end-start) || c["lossy"] != false {
			t.Errorf("wrong chunk for [%d,%d)", start, end)
		}
	}
	chunk(chunks[0], 0, 8000)
	chunk(chunks[1], 44000, 60000)
	plain := connect(t, server, "2026-07-28", "")
	page := callTool(t, plain, "output", map[string]any{"job": id})
	if page.StructuredContent != nil || !strings.Contains(page.Content[0].(*mcp.TextContent).Text, "bytes 8000 to 32000:") {
		t.Fatal("wrong shared cursor")
	}
	for _, test := range []struct {
		offset     any
		start, end int
	}{{nil, 32000, 56000}, {-2, 59998, 60000}, {60001, 60001, 60001}, {0, 0, 24000}, {nil, 24000, 48000}} {
		args := map[string]any{"job": id}
		if test.offset != nil {
			args["offset"] = test.offset
		}
		text, read = jobCall(t, session, "output", args)
		chunks = read["chunks"].([]any)
		if read["next_offset"] != json.Number(fmt.Sprint(test.end)) || !strings.Contains(text, fmt.Sprintf("bytes %d to %d:", test.start, test.end)) {
			t.Error(test)
		}
		if test.start < test.end {
			chunk(chunks[0], test.start, test.end)
		} else if len(chunks) != 0 {
			t.Error(chunks)
		}
	}
	text, read = jobCall(t, session, "run", map[string]any{"command": "printf '\\377\\376'"})
	invalid := read["chunks"].([]any)[0].(map[string]any)
	if invalid["text"] != "�" || invalid["lossy"] != true || read["next_offset"] != json.Number("2") || !strings.HasSuffix(text, "\n�") {
		t.Error(text, read)
	}
	_, list := jobCall(t, session, "output", map[string]any{})
	entries := list["jobs"].([]any)
	if len(entries) != 3 || entries[1].(map[string]any)["command_preview"] != "printf '%060000d' 0" {
		t.Error(list)
	}

	// Put only this test's logs in a writable directory to force eviction before run replies.
	evicted, err := newJobs("/etc/workspace/config.env", dir, defaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	session = connect(t, testServer(t, evicted), "2025-11-25", "structured")
	id = evicted.prefix + "-1"
	text, read = jobCall(t, session, "run", map[string]any{"command": "unlink " + filepath.Join(dir, id)})
	const forgotten = "the output of this job was forgotten"
	if read["job"].(map[string]any)["id"] != id || read["read_error"] != forgotten || !strings.HasSuffix(text, forgotten) || !reflect.DeepEqual(read["chunks"], []any{}) || read["next_offset"] != json.Number("0") {
		t.Error(text, read)
	}
	failed := callTool(t, session, "output", map[string]any{"job": id})
	if !failed.IsError || failed.StructuredContent != nil || failed.Content[0].(*mcp.TextContent).Text != forgotten {
		t.Error(failed)
	}
}
