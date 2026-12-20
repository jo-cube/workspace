package main

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Files move between the user's computer and the workspace with curl and a one-time key, so that neither their
// contents nor the token pass through the model. A key is for one file in one direction.
//
// The key is in the Authorization header and not in the address, because proxies, ours included, write
// addresses into their logs, and because a link or a web page can then never use it.
const (
	transferPath = "/mcp/file"
	keyPrefix    = "file-"
	keyTime      = 10 * time.Minute // until a transfer starts, and after one that was cut off
	stallTime    = time.Minute      // without a single byte
)

type transferLimits struct {
	keys    int // valid at the same time
	running int // transfers at the same time
	upload  int64
}

var defaultTransferLimits = transferLimits{keys: 100, running: 10, upload: 20 << 30}

type transfers struct {
	folders  []folder // the agent's folder and those that the owner opened
	records  string   // a directory that only the server can use
	limits   transferLimits
	failures *bucket
	active   sync.WaitGroup

	mu      sync.Mutex
	open    map[[sha256.Size]byte]*transfer // by hash, so that the time of a lookup tells nothing
	running int
}

type transfer struct {
	hash   [sha256.Size]byte
	path   string
	upload bool
	// What the key stands for is opened when the key is made, so nothing that happens to the path later can
	// lead elsewhere: the file of a download, the folder of an upload.
	file      *os.File
	overwrite bool
	timer     *time.Timer
	busy      bool
}

func newTransfers(folders []folder, records string, limits transferLimits) *transfers {
	ts := &transfers{folders: folders, records: records, limits: limits, open: map[[sha256.Size]byte]*transfer{},
		failures: &bucket{tokens: 10, max: 10, every: 6 * time.Second}}
	// If the server was killed during an upload, the unfinished file is still there.
	left, _ := filepath.Glob(filepath.Join(records, "upload-*"))
	for _, record := range left {
		if path, err := os.Readlink(record); err == nil {
			if dir, err := openFolder(filepath.Dir(path), false); err == nil {
				_ = unix.Unlinkat(dir, filepath.Base(path), 0)
				unix.Close(dir)
			}
		}
		os.Remove(record)
	}
	return ts
}

// place opens the folder of a path if the agent may use it for this direction. The server can reach more
// than the agent, so the path must be in a folder of the agent and must not contain a link.
func (ts *transfers) place(path string, upload bool) (*os.File, error) {
	var names []string
	for _, f := range ts.folders {
		if upload && !f.write {
			continue
		}
		if path != f.path && within(path, f.path) {
			dir, err := openFolder(filepath.Dir(path), upload)
			if err != nil {
				return nil, pathError(path, err)
			}
			return os.NewFile(uintptr(dir), filepath.Dir(path)), nil
		}
		names = append(names, f.path)
	}
	return nil, fmt.Errorf("%q is not a file in %s", path, strings.Join(names, " or "))
}

func pathError(path string, err error) error {
	if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
		return fmt.Errorf("%q is or contains a link, or a file in place of a folder; name the file itself", path)
	}
	return &fs.PathError{Op: "open", Path: path, Err: err}
}

func (ts *transfers) offerDownload(path string) (key string, size int64, err error) {
	dir, err := ts.place(path, false)
	if err != nil {
		return "", 0, err
	}
	defer dir.Close()
	// O_NONBLOCK: opening a pipe must not wait for its other end.
	fd, err := unix.Openat(int(dir.Fd()), filepath.Base(path), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", 0, pathError(path, err)
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err == nil && info.IsDir() {
		err = fmt.Errorf("%q is a folder; pack it into one file with tar and 'run' first", path)
	} else if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%q is not a regular file", path)
	}
	if err != nil {
		file.Close()
		return "", 0, err
	}
	key, err = ts.add(&transfer{path: path, file: file})
	return key, info.Size(), err
}

func (ts *transfers) offerUpload(path string, overwrite bool) (key string, err error) {
	dir, err := ts.place(path, true)
	if err != nil {
		return "", err
	}
	var info unix.Stat_t
	err = unix.Fstatat(int(dir.Fd()), filepath.Base(path), &info, unix.AT_SYMLINK_NOFOLLOW)
	switch {
	case errors.Is(err, unix.ENOENT):
		err = nil
	case err != nil:
	case info.Mode&unix.S_IFMT != unix.S_IFREG:
		err = fmt.Errorf("%q exists and is not a regular file", path)
	case !overwrite:
		err = fmt.Errorf("%q exists; set overwrite to replace it", path)
	}
	if err == nil {
		if err = unix.Faccessat(int(dir.Fd()), ".", unix.W_OK, 0); err != nil {
			err = &fs.PathError{Op: "write to", Path: dir.Name(), Err: err}
		}
	}
	if err != nil {
		dir.Close()
		return "", err
	}
	return ts.add(&transfer{path: path, upload: true, file: dir, overwrite: overwrite})
}

func (ts *transfers) add(t *transfer) (key string, err error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if len(ts.open) >= ts.limits.keys {
		t.file.Close()
		return "", fmt.Errorf("%d transfers wait to be started, which is the limit; start them, or wait until they expire", len(ts.open))
	}
	key = keyPrefix + rand.Text()
	t.hash = sha256.Sum256([]byte(key))
	ts.open[t.hash] = t
	t.timer = time.AfterFunc(keyTime, func() { ts.expire(t) })
	return key, nil
}

func (ts *transfers) expire(t *transfer) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if !t.busy && ts.open[t.hash] == t {
		delete(ts.open, t.hash)
		t.file.Close()
	}
}

// begin finds what the key of a request stands for, and keeps others from using it meanwhile.
func (ts *transfers) begin(key, method string) (t *transfer, status int, message string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t = ts.open[sha256.Sum256([]byte(key))]
	switch {
	case t == nil:
		if allowed, missed := ts.failures.take(time.Now()); allowed {
			log.Printf("refused a file transfer without a valid key (%d more since the last line)", missed)
		}
		return nil, http.StatusUnauthorized, "This key was used, has expired, or never existed. Ask for a new command."
	case t.upload && method != http.MethodPut:
		return nil, http.StatusMethodNotAllowed, "This key is for an upload with PUT."
	case !t.upload && method != http.MethodGet:
		return nil, http.StatusMethodNotAllowed, "This key is for a download with GET."
	case t.busy:
		return nil, http.StatusConflict, "This key is in use."
	case ts.running >= ts.limits.running:
		return nil, http.StatusServiceUnavailable, "Too many transfers at once. Try again when one has ended."
	}
	t.busy = true
	t.timer.Stop()
	ts.running++
	ts.active.Add(1)
	return t, 0, ""
}

func (ts *transfers) end(t *transfer, complete bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t.busy = false
	ts.running--
	if complete {
		delete(ts.open, t.hash)
		t.file.Close()
	} else {
		t.timer.Reset(keyTime)
	}
	ts.active.Done()
}

// wait lets transfers that were cut off clean up before the server ends.
func (ts *transfers) wait(limit time.Duration) {
	done := make(chan struct{})
	go func() { ts.active.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

func (ts *transfers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	// The editor has the same origin. No page may make use of a key, and no file may act as a page.
	header.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	if site := r.Header.Get("Sec-Fetch-Site"); foreignOrigin(r) || site != "" && site != "none" {
		http.Error(w, "Requests from web pages are refused.", http.StatusForbidden)
		return
	}
	t, status, message := ts.begin(bearer(r.Header), r.Method)
	if t == nil {
		http.Error(w, message, status)
		return
	}
	complete := false
	defer func() { ts.end(t, complete) }()
	client := &stallGuard{w, r.Body, http.NewResponseController(w)}
	defer client.release()
	if t.upload {
		complete = ts.receive(t, client, r)
	} else {
		complete = send(t, client, r)
	}
}

func send(t *transfer, client *stallGuard, r *http.Request) (complete bool) {
	client.Header().Set("Content-Type", "application/octet-stream")
	client.Header().Set("Content-Disposition", `attachment; filename="`+plainName(t.path)+`"`)
	if strings.Contains(r.Header.Get("Range"), ",") {
		r.Header.Del("Range") // one range continues a download; several make no sense here
	}
	size, err := t.file.Seek(0, io.SeekEnd)
	if err != nil {
		http.Error(client, "The file cannot be read.", http.StatusInternalServerError)
		return false
	}
	out := &counter{ResponseWriter: client}
	http.ServeContent(out, r, "", time.Time{}, t.file)
	err = cmp.Or(out.err, client.control.Flush())
	position, _ := t.file.Seek(0, io.SeekCurrent)
	complete = err == nil && position >= size
	log.Printf("download %q: sent %d bytes, up to %d of %d, to %s", t.path, out.sent, position, size, peer(r))
	return complete
}

func (ts *transfers) receive(t *transfer, client *stallGuard, r *http.Request) (complete bool) {
	size, err := ts.store(t, http.MaxBytesReader(client, client, ts.limits.upload), r.ContentLength)
	if err == nil {
		log.Printf("upload %q: stored %d bytes (overwrite=%t) from %s", t.path, size, t.overwrite, peer(r))
		client.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintf(client, "Stored %d bytes in %q.\n", size, t.path)
		return true
	}
	log.Printf("upload %q: failed after %d bytes from %s: %v", t.path, size, peer(r), err)
	var tooLong *http.MaxBytesError
	var local *fs.PathError
	status, message := http.StatusBadRequest, "The upload was cut off."
	switch {
	case errors.As(err, &tooLong):
		status, message = http.StatusRequestEntityTooLarge, fmt.Sprintf("The file is larger than %d GB.", tooLong.Limit>>30)
	case errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT):
		status, message = http.StatusInsufficientStorage, "The disk of the workspace does not have enough space."
	case errors.Is(err, unix.EEXIST):
		status, message = http.StatusConflict, "The file exists by now. Ask for a command that may overwrite it."
	case errors.As(err, &local):
		status, message = http.StatusInternalServerError, fmt.Sprintf("The file cannot be stored: %v.", local.Err)
	}
	http.Error(client, message+" Nothing was stored.", status)
	return false
}

// store writes to a temporary name in the same folder. The last step is a rename, so the file appears at
// once and complete.
func (ts *transfers) store(t *transfer, body io.Reader, announced int64) (size int64, err error) {
	dir, name := int(t.file.Fd()), filepath.Base(t.path)
	failed := func(err error) error { return &fs.PathError{Op: "store", Path: t.path, Err: err} }
	if announced > ts.limits.upload {
		return 0, &http.MaxBytesError{Limit: ts.limits.upload}
	}
	var disk unix.Statfs_t
	if err := unix.Fstatfs(dir, &disk); err == nil && announced > 0 && uint64(announced) > disk.Bavail*uint64(disk.Bsize) {
		return 0, failed(unix.ENOSPC)
	}

	temporary := ".upload-" + rand.Text()
	record := filepath.Join(ts.records, temporary[1:])
	if err := os.Symlink(filepath.Join(t.file.Name(), temporary), record); err != nil {
		return 0, failed(err)
	}
	defer os.Remove(record)
	fd, err := unix.Openat(dir, temporary, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return 0, failed(err)
	}
	defer unix.Unlinkat(dir, temporary, 0)
	file := os.NewFile(uintptr(fd), t.path)
	size, err = io.Copy(file, body)
	if err == nil {
		err = file.Chmod(uploadMode(dir, name))
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return size, err
	}

	if t.overwrite {
		err = unix.Renameat(dir, temporary, dir, name)
	} else if err = unix.Renameat2(dir, temporary, dir, name, unix.RENAME_NOREPLACE); err == unix.EINVAL {
		err = unix.Linkat(dir, temporary, dir, name, 0) // for file systems without that flag
	}
	if err != nil {
		return size, failed(err)
	}
	return size, nil
}

// uploadMode keeps the mode of a file that is replaced. The owner, a member of the group agent, can edit
// new files and those that were the owner's.
func uploadMode(dir int, name string) os.FileMode {
	var old unix.Stat_t
	if err := unix.Fstatat(dir, name, &old, unix.AT_SYMLINK_NOFOLLOW); err != nil || old.Mode&unix.S_IFMT != unix.S_IFREG {
		return 0o664
	}
	mode := os.FileMode(old.Mode & 0o777)
	if int(old.Uid) != os.Geteuid() {
		mode |= 0o660
	}
	return mode
}

// stallGuard cuts the connection if no data moves for stallTime.
type stallGuard struct {
	http.ResponseWriter
	body    io.ReadCloser
	control *http.ResponseController
}

func (g *stallGuard) Read(data []byte) (int, error) {
	_ = g.control.SetReadDeadline(time.Now().Add(stallTime))
	return g.body.Read(data)
}

func (g *stallGuard) Close() error { return g.body.Close() }

func (g *stallGuard) Write(data []byte) (int, error) {
	_ = g.control.SetWriteDeadline(time.Now().Add(stallTime))
	return g.ResponseWriter.Write(data)
}

// release takes the limits off: the proxy uses the connection again for other requests.
func (g *stallGuard) release() {
	_ = g.control.SetReadDeadline(time.Time{})
	_ = g.control.SetWriteDeadline(time.Time{})
}

type counter struct {
	http.ResponseWriter
	sent int64
	err  error
}

func (c *counter) Write(data []byte) (int, error) {
	n, err := c.ResponseWriter.Write(data)
	c.sent += int64(n)
	c.err = cmp.Or(c.err, err)
	return n, err
}

// peer is the address that connected to the workspace, which may be that of another proxy.
func peer(r *http.Request) string {
	return fmt.Sprintf("%q", r.Header.Get("X-Forwarded-For"))
}

// The commands run in a shell on the user's computer, and we do not know which. So nothing in them may have
// a meaning in any shell, whatever the file or the host is called.
var plainHost = regexp.MustCompile(`^(\[[0-9a-fA-F:.]+\]|[A-Za-z0-9._-]+)(:[0-9]+)?$`)

func plainName(path string) string {
	name := strings.Map(func(r rune) rune {
		if r < 0x80 && (r >= '0' && r <= '9' || r|0x20 >= 'a' && r|0x20 <= 'z' || strings.ContainsRune("._-", r)) {
			return r
		}
		return '_'
	}, filepath.Base(path))
	return cmp.Or(strings.TrimLeft(name, ".-"), "file")
}

// baseAddress guesses how the client reached us. Caddy sets the scheme.
func baseAddress(header http.Header) string {
	scheme, host := "http", header.Get("Host")
	if header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	if !plainHost.MatchString(host) {
		host = "localhost:8080"
	}
	return scheme + "://" + host
}

func downloadReply(base, key, path string, size int64) string {
	return fmt.Sprintf(`Run this on the user's computer, not in the workspace, within %d minutes. The command works for one download.

curl -fsSL -H "Authorization: Bearer %s" -o "%s" "%s%s"

The file has %d bytes. The command replaces a local file of that name; choose another name after -o if needed. If the download breaks off, run it again with -C - added.
%s`, keyTime/time.Minute, key, plainName(path), base, transferPath, size, wrongAddress(base))
}

func uploadReply(base, key, path string) string {
	return fmt.Sprintf(`Run this on the user's computer, not in the workspace, within %d minutes, with the local file in place of FILE. The command works for one upload.

curl --fail-with-body -sSL -H "Authorization: Bearer %s" -T "FILE" "%s%s"

It prints "Stored" and the size when %q is complete. If a proxy refuses the size (status 413), split the file, upload the parts, and join them with 'run'.
%s`, keyTime/time.Minute, key, base, transferPath, path, wrongAddress(base))
}

func wrongAddress(base string) string {
	return fmt.Sprintf("If this address does not work, replace %s with the address of this MCP server in the user's configuration, without /mcp.", base)
}
