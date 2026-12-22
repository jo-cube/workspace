package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sys/unix"
)

var imageVersion = "dev" // set by the linker when building the image

const (
	defaultWait = 50 // some clients give up after 60 s
	maxReply    = 24_000
	headReply   = 8_000
	defaultTime = time.Hour
	maxTime     = 24 * time.Hour
	maxEdit     = 10 << 20
)

type runInput struct {
	Command     string `json:"command" jsonschema:"Bash script. Command text is logged. Keep secrets out."`
	Cwd         string `json:"cwd,omitempty" jsonschema:"Working directory. Relative paths start at /workspace/agent (the default)."`
	Input       string `json:"input,omitempty" jsonschema:"Text for the command's standard input. Default: empty."`
	WaitSeconds *int   `json:"wait_seconds,omitempty"`
	TimeLimit   int    `json:"time_limit_seconds,omitempty" jsonschema:"Stop the command after this many seconds, at most 86400 (24 h). Default: 3600 (1 h)."`
}

type outputInput struct {
	Job         string `json:"job,omitempty" jsonschema:"Job ID. Omit to list jobs."`
	Offset      *int64 `json:"offset,omitempty" jsonschema:"Start byte. Use 0 to reread from the start or -2000 for the last 2000 bytes. Default: the job's shared read position."`
	WaitSeconds int    `json:"wait_seconds,omitempty"`
}

type stopInput struct {
	Job string `json:"job" jsonschema:"Job ID."`
}

type writeInput struct {
	Path    string  `json:"path" jsonschema:"File, absolute or relative to /workspace/agent. Missing directories are created."`
	Content *string `json:"content,omitempty" jsonschema:"The complete new content. Creates the file or overwrites it."`
	OldText string  `json:"old_text,omitempty" jsonschema:"Exact text to replace. Must occur once in a regular file of at most 10 MiB."`
	NewText string  `json:"new_text,omitempty" jsonschema:"Replacement for old_text. Empty deletes it."`
}

type downloadInput struct {
	Path string `json:"path" jsonschema:"File in the workspace, absolute or relative to /workspace/agent."`
}

type uploadInput struct {
	Path      string `json:"path" jsonschema:"Where to store the file in the workspace, with its name, absolute or relative to /workspace/agent. Missing directories are created."`
	Overwrite bool   `json:"overwrite,omitempty" jsonschema:"Replace the file if it exists. Default: false."`
}

func schema[T any]() *jsonschema.Schema {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Advertise the effective wait without rejecting clients that still send 50.
func waitSchema[T any](description string) *jsonschema.Schema {
	s := schema[T]()
	s.Properties["wait_seconds"].Description = description
	return s
}

const workHere = "Run Bash as agent (no root) in " + agentFolder + " on Linux, with $TMPDIR for temporary files (/tmp is blocked). "
const recoverJob = "After a lost reply, don't rerun the command. List jobs with output, then call output with the job ID and offset=0."

func newServer(js *jobs, files *transfers, structured bool) *mcp.Server {
	maxWait, err := strconv.Atoi(os.Getenv("MCP_MAX_WAIT_SECONDS"))
	if err != nil || maxWait < 1 || maxWait > defaultWait {
		maxWait = defaultWait
	}
	guides := guideHint()
	server := mcp.NewServer(&mcp.Implementation{Name: "workspace", Version: imageVersion}, &mcp.ServerOptions{
		Instructions: instructions(maxWait) + guides,
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	yes, no := true, false
	var runSchema, outputSchema, stopSchema any
	if structured {
		runSchema = schema[jobRead]()
		outputSchema = &jsonschema.Schema{Type: "object", OneOf: []*jsonschema.Schema{schema[jobRead](), schema[jobList]()}}
		stopSchema = schema[stopResult]()
	}
	jobReply := func(text string, data any) (*mcp.CallToolResult, any, error) {
		if !structured {
			data = nil
		}
		return reply(text), data, nil
	}

	mcp.AddTool(server, &mcp.Tool{
		Name:         "run",
		InputSchema:  waitSchema[runInput](fmt.Sprintf("Seconds to wait, 0 to %d. Default: %d. Use 0 to return immediately.", maxWait, maxWait)),
		OutputSchema: runSchema,
		Description: workHere + "Each call starts a fresh login shell. Use it to read files too. " +
			"Returns a job ID, combined stdout and stderr, and exit code when known. " +
			"The job continues past wait_seconds (0 returns immediately). Background processes keep it alive. " +
			"Use output to wait or read skipped bytes. Use stop to end the job. " + recoverJob + guides,
		Annotations: &mcp.ToolAnnotations{Title: "Run a command", DestructiveHint: &yes, OpenWorldHint: &yes},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in runInput) (*mcp.CallToolResult, any, error) {
		cwd := resolve(in.Cwd)
		record(req, "run cwd=%q input=%d bytes: %q", cwd, len(in.Input), shorten(in.Command, 4000))
		if strings.TrimSpace(in.Command) == "" {
			return nil, nil, errors.New("command is empty")
		}
		limit := time.Duration(in.TimeLimit) * time.Second
		if in.TimeLimit == 0 {
			limit = defaultTime
		}
		if in.TimeLimit < 0 || in.TimeLimit > int(maxTime/time.Second) {
			return nil, nil, errors.New("time_limit_seconds must be between 1 and 86400")
		}
		wait := maxWait
		if in.WaitSeconds != nil {
			wait = *in.WaitSeconds
		}
		j, err := js.start(in.Command, cwd, in.Input, limit)
		if err != nil {
			return nil, nil, err
		}
		deadline := time.Now().Add(time.Duration(maxWait) * time.Second)
		if j.wait(ctx, j.exited, waitTime(wait, maxWait)) {
			// Usually everything has ended with the command; otherwise let its last output arrive.
			j.wait(ctx, j.done, min(200*time.Millisecond, time.Until(deadline)))
		}
		read := j.read(nil, true)
		return jobReply(read.text(true), read)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:         "output",
		InputSchema:  waitSchema[outputInput](fmt.Sprintf("Seconds to wait for the job to end, 0 to %d. Default: 0.", maxWait)),
		OutputSchema: outputSchema,
		Description: "List jobs, or give a job ID for its status and up to 24,000 bytes of output. " +
			"Each read moves the shared position, even with an explicit offset. A second chunk from run only previews the tail.",
		Annotations: &mcp.ToolAnnotations{Title: "Read job output", ReadOnlyHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in outputInput) (*mcp.CallToolResult, any, error) {
		record(req, "output job=%q", in.Job)
		if in.Job == "" {
			list := jobList{Jobs: []listedJob{}}
			for _, j := range js.all() {
				list.Jobs = append(list.Jobs, listedJob{j.status(), shorten(strings.ReplaceAll(j.command, "\n", " "), 120)})
			}
			return jobReply(list.text(), list)
		}
		j, err := js.find(in.Job)
		if err != nil {
			return nil, nil, err
		}
		j.wait(ctx, j.done, waitTime(in.WaitSeconds, maxWait))
		read := j.read(in.Offset, false)
		if read.ReadError != "" {
			return nil, nil, errors.New(read.ReadError)
		}
		return jobReply(read.text(false), read)
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:         "stop",
		OutputSchema: stopSchema,
		Description:  "Stop the entire job, including background processes. They get 3 seconds before a forced stop.",
		Annotations:  &mcp.ToolAnnotations{Title: "Stop a job", DestructiveHint: &yes, IdempotentHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in stopInput) (*mcp.CallToolResult, any, error) {
		record(req, "stop job=%q", in.Job)
		j, err := js.find(in.Job)
		if err != nil {
			return nil, nil, err
		}
		js.stop(j, byRequest)
		status := j.status()
		return jobReply(status.String(), stopResult{status})
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "write",
		Description: "Write a text file without shell quoting. Give content for the whole file or old_text and new_text for one edit. " +
			"This can replace a read-only file in a writable directory. The request must fit in 8 MiB. For larger files use upload.",
		Annotations: &mcp.ToolAnnotations{Title: "Write a file", DestructiveHint: &yes, OpenWorldHint: &no},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in writeInput) (*mcp.CallToolResult, any, error) {
		path := resolve(in.Path)
		size := len(in.NewText)
		if in.Content != nil {
			size = len(*in.Content)
		}
		record(req, "write %q (%d bytes, replace=%t)", path, size, in.OldText != "")
		text, err := js.write(path, in)
		if err != nil {
			return nil, nil, err
		}
		return reply(text), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "download",
		Description: "Get a private curl command to copy a regular file from the workspace to the user's computer. " +
			"Review and run it there. It overwrites the local destination. Pack folders with tar first. No symbolic links.",
		Annotations: &mcp.ToolAnnotations{Title: "Fetch a file", ReadOnlyHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in downloadInput) (*mcp.CallToolResult, any, error) {
		path := resolve(in.Path)
		record(req, "download %q", path)
		key, size, err := files.offerDownload(path)
		if err != nil {
			return nil, nil, err
		}
		return reply(downloadReply(baseAddress(req.Extra.Header), key, path, size)), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "upload",
		Description: "Get a private curl command to send up to 20 GiB to a writable workspace folder. " +
			"Review it, replace FILE with the local path and run it on the user's computer. No symbolic links at the destination.",
		Annotations: &mcp.ToolAnnotations{Title: "Send a file", DestructiveHint: &yes, OpenWorldHint: &no},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in uploadInput) (*mcp.CallToolResult, any, error) {
		path := resolve(in.Path)
		record(req, "upload %q (overwrite=%t)", path, in.Overwrite)
		key, err := files.offerUpload(path, in.Overwrite)
		if err != nil {
			return nil, nil, err
		}
		return reply(uploadReply(baseAddress(req.Extra.Header), key, path)), nil, nil
	})
	return server
}

const helpDir = "/usr/local/share/workspace/help"

var guideName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}\.md$`)

func guidePermissions(info os.FileInfo) string {
	switch {
	case info.Sys().(*syscall.Stat_t).Uid != 0:
		return "not owned by root"
	case info.Mode()&0o022 != 0:
		return "writable by group or others"
	case info.Mode()&0o004 == 0:
		return "not readable by everyone"
	case info.IsDir() && info.Mode()&0o001 == 0:
		return "not searchable by everyone"
	}
	return ""
}

// The plain and structured servers share one scan and one set of warnings.
var guideHint = sync.OnceValue(func() string {
	dir, err := os.Lstat(helpDir)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		log.Printf("skipping guide directory: %v", err)
		return ""
	}
	if !dir.IsDir() {
		log.Printf("skipping guide directory %s: not a directory", helpDir)
		return ""
	}
	if reason := guidePermissions(dir); reason != "" {
		log.Printf("skipping guide directory %s: %s", helpDir, reason)
		return ""
	}
	entries, err := os.ReadDir(helpDir)
	if err != nil {
		log.Printf("skipping guide directory: %v", err)
		return ""
	}
	return guideList(entries)
})

// Only names go into discovery. Don't follow links or open guides.
func guideList(entries []os.DirEntry) string {
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !guideName.MatchString(name) {
			log.Printf("skipping guide %q: invalid name", name)
			continue
		}
		file, err := entry.Info()
		if err != nil {
			log.Printf("skipping guide %q: %v", name, err)
		} else if !file.Mode().IsRegular() {
			log.Printf("skipping guide %q: not a regular file", name)
		} else if reason := guidePermissions(file); reason != "" {
			log.Printf("skipping guide %q: %s", name, reason)
		} else {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	list := strings.Join(names, ", ")
	return "\nTo read a guide, use run with /usr/bin/cat " + helpDir + "/FILE. Choose from " + list + "."
}

// The server's PATH starts with writable directories in the agent's home. Only
// advertise programs from the image, without running them or a login shell.
func imageTools() []string {
	var found []string
	dirs := filepath.SplitList(os.Getenv("PATH"))
	for _, tool := range []string{"git", "gh", "jq", "yq", "rg", "fd", "make", "just", "tmux", "python3", "uv", "node", "npm", "java", "gradle",
		"kotlin", "go", "cargo", "cc", "duckdb", "sqlite3", "psql", "redis-cli", "kcat", "kubectl", "helm", "curl", "xh", "grpcurl", "oha", "ganda", "hyperfine", "gdb"} {
		for _, dir := range dirs {
			if !within(dir, "/usr") && !within(dir, "/opt") {
				continue
			}
			path, err := exec.LookPath(filepath.Join(dir, tool))
			if err != nil {
				continue
			}
			if real, err := filepath.EvalSymlinks(path); err == nil && (within(real, "/usr") || within(real, "/opt")) {
				found = append(found, tool)
				break
			}
		}
	}
	return found
}

func instructions(maxWait int) string {
	text := workHere + fmt.Sprintf("Each run waits up to %d s. Longer jobs continue. Use output with the job ID to wait or read more. ", maxWait) +
		recoverJob + "\nThe owner can see your work. Other projects require explicit sharing. Files survive container replacement only on persistent storage. " +
		"Your home is " + agentHome + ". $HOME/.local/bin is on PATH."
	if open := usableFolders(); len(open) > 0 {
		text += " The owner also shared " + strings.Join(open, ", ") + "."
	}
	if version := landlockVersion(); version < 3 {
		text += fmt.Sprintf("\nWith Landlock %d, jobs lack openat2, truncate and io_uring. Keep LD_PRELOAD for compatibility.", version)
		if version == 1 {
			text += " For cross-directory moves use copies. Stage atomic renames in the destination directory."
		}
	}
	found := imageTools()
	if len(found) > 0 {
		text += "\nImage tools include " + strings.Join(found, ", ") + "."
	}
	var installs []string
	for _, cmd := range []string{"uv tool install", "npm install -g", "go install", "cargo install"} {
		if tool, _, _ := strings.Cut(cmd, " "); slices.Contains(found, tool) {
			installs = append(installs, cmd)
		}
	}
	if len(installs) > 0 {
		text += " Use " + strings.Join(installs, ", ") + " to install programs on PATH under $HOME."
	}
	return text
}

func reply(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.ToValidUTF8(text, "\uFFFD")}}}
}

var anyKey = regexp.MustCompile(keyPrefix + `\w+`)

// record logs a call before it has any effect. File contents never get here, and neither does the token
// or the key of a transfer: if a command contains one, it is replaced.
func record(req *mcp.CallToolRequest, format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if req != nil && req.Extra != nil {
		if token := bearer(req.Extra.Header); token != "" {
			line = strings.ReplaceAll(line, token, "[token]")
		}
	}
	log.Print(anyKey.ReplaceAllString(line, keyPrefix+"[hidden]"))
}

func bearer(header http.Header) string {
	scheme, token, _ := strings.Cut(header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func resolve(path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(agentFolder, path)
	}
	return filepath.Clean(path)
}

func waitTime(seconds, maxWait int) time.Duration {
	return time.Duration(min(max(seconds, 0), maxWait)) * time.Second
}

func shorten(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return fmt.Sprintf("%s… (%d bytes more)", strings.ToValidUTF8(text[:max], ""), len(text)-max)
}

// write runs writeFile in a process of its own, locked in like a job: the server can reach more than the agent,
// and a path can contain links, which the agent may change at any time.
func (js *jobs) write(path string, in writeInput) (string, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	var out, failure strings.Builder
	cmd := exec.Command("/proc/self/exe", "jail", "job", js.configFile, "/proc/self/exe", "write", path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(data), &out, &failure
	js.mu.Lock()
	if err = cmd.Start(); err == nil {
		js.supervisors[cmd.Process.Pid] = true // or the end of a job would take it for an orphan
	}
	js.mu.Unlock()
	if err != nil {
		return "", err
	}
	err = cmd.Wait()
	js.mu.Lock()
	delete(js.supervisors, cmd.Process.Pid)
	js.mu.Unlock()
	if err != nil {
		return "", errors.New(cmp.Or(strings.TrimSpace(failure.String()), err.Error()))
	}
	return out.String(), nil
}

// writeInJail is the other side of write.
func writeInJail(path string) error {
	var in writeInput
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		return err
	}
	text, err := writeFile(path, in)
	fmt.Print(text)
	return err
}

func writeFile(path string, in writeInput) (string, error) {
	if (in.Content == nil) == (in.OldText == "") {
		return "", errors.New("give either content, or old_text and new_text")
	}
	if in.Content != nil {
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			return "", err
		}
		if err := replace(path, []byte(*in.Content)); err != nil {
			return "", err
		}
		return fmt.Sprintf("Wrote %d bytes to %s.", len(*in.Content), path), nil
	}

	// O_NONBLOCK: opening a pipe must not wait for its other end.
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > maxEdit {
		return "", fmt.Errorf("%s is not a regular file of at most %d MB", path, maxEdit>>20)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxEdit+1))
	if err != nil {
		return "", err
	}
	if count := bytes.Count(data, []byte(in.OldText)); count != 1 {
		return "", fmt.Errorf("old_text occurs %d times in %s; it must occur exactly once", count, path)
	}
	if err := replace(path, bytes.Replace(data, []byte(in.OldText), []byte(in.NewText), 1)); err != nil {
		return "", err
	}
	return fmt.Sprintf("Replaced one piece of text in %s.", path), nil
}

// replace writes a file in place, which keeps its owner and mode. A file of the owner that the agent may
// not change, in a directory where it may, is replaced by one of the agent's.
func replace(path string, data []byte) error {
	write := func(flags int) error {
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|unix.O_NONBLOCK|flags, 0o666)
		if err != nil {
			return err
		}
		if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
			file.Close()
			return fmt.Errorf("%s is not a regular file", path)
		}
		_, err = file.Write(data)
		return errors.Join(err, file.Close())
	}
	err := write(os.O_TRUNC)
	if !errors.Is(err, os.ErrPermission) {
		return err
	}
	info, statErr := os.Lstat(path)
	if statErr != nil || !info.Mode().IsRegular() || os.Remove(path) != nil {
		return err
	}
	if err := write(os.O_EXCL); err != nil {
		return err
	}
	return os.Chmod(path, info.Mode().Perm()|0o660)
}
