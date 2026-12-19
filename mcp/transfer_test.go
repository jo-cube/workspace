package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sys/unix"
)

type transferTest struct {
	*testing.T
	*transfers
	own, read, closed string // folders: the agent's, one open for reading, one that only the server can use
	server            *httptest.Server
}

func newTransferTest(t *testing.T, limits transferLimits) transferTest {
	test := transferTest{T: t, own: t.TempDir(), read: t.TempDir(), closed: t.TempDir()}
	test.transfers = newTransfers([]folder{{test.own, true}, {test.read, false}}, test.closed, limits)
	mux := http.NewServeMux()
	mux.Handle(transferPath, test.transfers)
	test.server = httptest.NewServer(mux)
	t.Cleanup(test.server.Close)
	return test
}

func (t transferTest) put(path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (t transferTest) offer(key string, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func (t transferTest) offerFile(path string) string {
	t.Helper()
	key, _, err := t.offerDownload(path)
	return t.offer(key, err)
}

func (t transferTest) ask(method, key, body string, header ...string) (status int, text string, answer http.Header) {
	t.Helper()
	request, _ := http.NewRequest(method, t.server.URL+transferPath, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+key)
	for i := 0; i < len(header); i += 2 {
		request.Header.Set(header[i], header[i+1])
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(data), response.Header
}

func (t transferTest) expect(what string, want int, method, key, body string, header ...string) string {
	t.Helper()
	status, text, _ := t.ask(method, key, body, header...)
	if status != want {
		t.Errorf("%s: got %d %q, want %d", what, status, text, want)
	}
	return text
}

// files fails the test if the agent's folder has other files than these.
func (t transferTest) files(want ...string) {
	t.Helper()
	entries, _ := os.ReadDir(t.own)
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("the folder has %q, want %q", got, want)
	}
}

func TestDownload(t *testing.T) {
	test := newTransferTest(t, defaultTransferLimits)
	path := test.put(filepath.Join(test.own, "page.html"), "<script>1</script>")
	key := test.offerFile(path)
	test.expect("the other direction", 405, "PUT", key, "x")
	test.expect("only the header", 405, "HEAD", key, "")
	test.expect("a guess", 401, "GET", key[:len(key)-1]+"0", "")
	test.expect("another site", 403, "GET", key, "", "Origin", "https://evil.example")
	test.expect("a link in a web page", 403, "GET", key, "", "Sec-Fetch-Site", "cross-site")
	test.expect("a script of the editor's origin", 403, "GET", key, "", "Sec-Fetch-Site", "same-origin")

	if got := test.expect("the first part", 206, "GET", key, "", "Range", "bytes=0-3"); got != "<scr" {
		t.Errorf("first part: %q", got)
	}
	os.Rename(path, path+".old")
	test.put(path, "something else")
	if got := test.expect("the rest", 206, "GET", key, "", "Range", "bytes=4-"); got != "ipt>1</script>" {
		t.Errorf("rest: %q", got)
	}
	test.expect("a second time", 401, "GET", key, "")

	status, _, header := test.ask("GET", test.offerFile(path), "")
	for name, want := range map[string]string{"Content-Type": "application/octet-stream", "X-Content-Type-Options": "nosniff",
		"Cache-Control": "no-store", "Content-Disposition": `attachment; filename="page.html"`} {
		if header.Get(name) != want || status != 200 {
			t.Errorf("%d, %s: %q", status, name, header.Get(name))
		}
	}
	empty := test.offerFile(test.put(filepath.Join(test.read, "empty"), ""))
	test.expect("an empty file", 200, "GET", empty, "")
	test.expect("an empty file, a second time", 401, "GET", empty, "")
}

func TestUpload(t *testing.T) {
	test := newTransferTest(t, transferLimits{keys: 100, running: 10, upload: 1000})
	path := filepath.Join(test.own, "new", "it's \"a\"\nfile")
	key := test.offer(test.offerUpload(path, false))
	test.expect("the other direction", 405, "GET", key, "")
	test.expect("too long", 413, "PUT", key, strings.Repeat("x", 1001))
	test.expect("an upload", 200, "PUT", key, "data")
	test.expect("a second time", 401, "PUT", key, "other")
	if data, err := os.ReadFile(path); string(data) != "data" {
		t.Errorf("got %q, %v", data, err)
	}

	path = filepath.Join(test.own, "file")
	key = test.offer(test.offerUpload(path, false))
	test.put(path, "made meanwhile")
	test.expect("a file made meanwhile", 409, "PUT", key, "data")
	if _, err := test.offerUpload(path, false); err == nil {
		t.Error("an existing file needs overwrite")
	}
	test.expect("overwrite", 200, "PUT", test.offer(test.offerUpload(path, true)), "")
	if info, _ := os.Stat(path); info.Size() != 0 || info.Mode().Perm() != 0o600 {
		t.Errorf("after overwriting: %v", info)
	}

	// A client that announces more than it sends.
	key = test.offer(test.offerUpload(path, true))
	connection, err := net.Dial("tcp", test.server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(connection, "PUT "+transferPath+" HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer "+key+"\r\nContent-Length: 500\r\n\r\npart")
	for range 100 {
		if left, _ := filepath.Glob(filepath.Join(test.own, ".upload-*")); len(left) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	test.expect("a key in use", 409, "PUT", key, "data")
	connection.Close()
	test.wait(5 * time.Second)
	test.files("file", "new")
	test.expect("again after an interruption", 200, "PUT", key, "data")
	test.files("file", "new")
	if left, _ := os.ReadDir(test.closed); len(left) != 0 {
		t.Errorf("records left: %v", left)
	}
}

func TestTransferPaths(t *testing.T) {
	test := newTransferTest(t, defaultTransferLimits)
	test.put(filepath.Join(test.closed, "job"), "theirs")
	test.put(filepath.Join(test.read, "data"), "data")
	os.Mkdir(filepath.Join(test.own, "folder"), 0o700)
	os.Symlink(test.closed, filepath.Join(test.own, "link"))
	os.Symlink(filepath.Join(test.closed, "job"), filepath.Join(test.own, "file-link"))
	if err := unix.Mkfifo(filepath.Join(test.own, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{test.closed + "/job", test.own + "/link/job", test.own + "/file-link", test.own + "/pipe",
		test.own + "/folder", test.own, test.own + "-other", test.own + "/missing", "/dev/zero", "/etc/passwd", "/proc/self/environ",
		resolve(test.own + "/../" + filepath.Base(test.closed) + "/job")} {
		if _, _, err := test.offerDownload(path); err == nil {
			t.Errorf("download of %s", path)
		}
	}
	for _, path := range []string{test.closed + "/new", test.own + "/link/new", test.own + "/link/sub/new", test.own + "/file-link",
		test.own + "/pipe", test.own + "/folder", test.own, test.read + "/new", "/dev/null"} {
		if _, err := test.offerUpload(path, true); err == nil {
			t.Errorf("upload to %s", path)
		}
	}

	// A folder that is swapped for a link after the key was made.
	key := test.offer(test.offerUpload(filepath.Join(test.own, "folder", "new"), true))
	os.Rename(filepath.Join(test.own, "folder"), filepath.Join(test.own, "moved"))
	os.Symlink(test.closed, filepath.Join(test.own, "folder"))
	test.expect("a swapped folder", 200, "PUT", key, "data")
	if data, _ := os.ReadFile(filepath.Join(test.own, "moved", "new")); string(data) != "data" {
		t.Errorf("the upload went elsewhere: %q", data)
	}
	if entries, _ := os.ReadDir(test.closed); len(entries) != 1 {
		t.Errorf("the closed folder has %v", entries)
	}
}

func TestTransferLimits(t *testing.T) {
	test := newTransferTest(t, transferLimits{keys: 2, running: 0, upload: 1000})
	path := test.put(filepath.Join(test.own, "file"), "data")
	key := test.offerFile(path)
	test.expect("too many transfers", 503, "GET", key, "")
	test.offerFile(path)
	if _, _, err := test.offerDownload(path); err == nil {
		t.Error("more keys than allowed")
	}
	test.transfers.open = newTransfers(nil, test.closed, defaultTransferLimits).open
	test.expect("a key from before a restart", 401, "GET", key, "")

	// What a server leaves behind that was killed during an upload.
	test.put(filepath.Join(test.own, ".upload-x"), "part")
	os.Symlink(filepath.Join(test.own, ".upload-x"), filepath.Join(test.closed, "upload-x"))
	newTransfers(nil, test.closed, defaultTransferLimits)
	test.files("file")
}

func TestKeyExpires(t *testing.T) {
	own, records := t.TempDir(), t.TempDir()
	path := filepath.Join(own, "file")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) { // the clock there jumps ahead
		ts := newTransfers([]folder{{own, true}}, records, defaultTransferLimits)
		key, _, err := ts.offerDownload(path)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(keyTime - time.Second)
		transfer, _, message := ts.begin(key, "GET")
		if transfer == nil {
			t.Fatal(message)
		}
		time.Sleep(2 * keyTime) // a transfer may take longer, and one that broke off can be tried again
		ts.end(transfer, false)
		time.Sleep(keyTime - time.Second)
		if transfer, _, message = ts.begin(key, "GET"); transfer == nil {
			t.Fatal(message)
		}
		ts.end(transfer, false)
		time.Sleep(keyTime + time.Second)
		if transfer, _, _ = ts.begin(key, "GET"); transfer != nil || len(ts.open) != 0 {
			t.Error("the key still works")
		}
	})
}

// The commands may have nothing from the workspace in them that a shell could understand.
func TestTransferCommands(t *testing.T) {
	var out strings.Builder
	defer captureLog(&out)()
	test := newTransferTest(t, defaultTransferLimits)
	// Like behind Caddy: on a TCP port of this machine, the library accepts only localhost as host name.
	socket := filepath.Join(t.TempDir(), "socket")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(mcpHandler(&jobs{}, test.transfers))
	server.Listener.Close()
	server.Listener = listener
	server.Start()
	defer server.Close()
	evil := "$(touch x)`id`';\"\n%PATH%&.sh"
	test.put(filepath.Join(test.own, evil), "")
	for _, client := range []struct{ host, proto, base string }{
		{"workspace.example.com", "https", "https://workspace.example.com"},
		{"[::1]:8080", "http", "http://[::1]:8080"},
		{`x";id;"`, "ftp", "http://localhost:8080"},
	} {
		session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(),
			&mcp.StreamableClientTransport{Endpoint: "http://x/", HTTPClient: &http.Client{Transport: asClient{socket, client.host, client.proto}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for tool, command := range map[string]string{
			"download": `curl -fsSL -H "Authorization: Bearer file-\w{26}" -o "__touch_x__id______PATH__.sh" "` + regexp.QuoteMeta(client.base) + `/mcp/file"`,
			"upload":   `curl --fail-with-body -sSL -H "Authorization: Bearer file-\w{26}" -T "FILE" "` + regexp.QuoteMeta(client.base) + `/mcp/file"`,
		} {
			arguments := map[string]any{"path": filepath.Join(test.own, evil)}
			if tool == "upload" {
				arguments["overwrite"] = true
			}
			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
			if err != nil {
				t.Fatal(err)
			}
			text := result.Content[0].(*mcp.TextContent).Text
			if !regexp.MustCompile("(?m)^" + command + "$").MatchString(text) {
				t.Errorf("%s as %v: %s", tool, client, text)
			}
		}
		session.Close()
	}
	record(nil, "run %q", "curl -H 'Authorization: Bearer "+test.offerFile(filepath.Join(test.own, evil))+"'")
	if regexp.MustCompile(keyPrefix + `\w`).MatchString(out.String()) {
		t.Errorf("the log has a key: %s", out.String())
	}
}

type asClient struct{ socket, host, proto string }

func (c asClient) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Forwarded-Proto", c.proto)
	r.Header.Set("X-Forwarded-Host", "evil.example")
	r.Host = c.host
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(context.Context, string, string) (net.Conn, error) {
		return net.Dial("unix", c.socket)
	}}
	return transport.RoundTrip(r)
}
