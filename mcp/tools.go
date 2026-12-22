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
	"strconv"
	"strings"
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
	Command     string `json:"command" jsonschema:"Command line for bash. Pipes, &&, heredocs and several lines work."`
	Cwd         string `json:"cwd,omitempty" jsonschema:"Directory to run in, absolute or relative to /workspace/agent. Default: /workspace/agent."`
	Input       string `json:"input,omitempty" jsonschema:"Text for the command's standard input. Default: empty."`
	WaitSeconds *int   `json:"wait_seconds,omitempty"`
	TimeLimit   int    `json:"time_limit_seconds,omitempty" jsonschema:"Stop the command after this many seconds, at most 86400 (24 h). Default: 3600 (1 h)."`
}

type outputInput struct {
	Job         string `json:"job,omitempty" jsonschema:"Job id. Leave it out to list all jobs."`
	Offset      *int64 `json:"offset,omitempty" jsonschema:"Byte to start from; negative counts from the end, such as -2000 for the last 2000 bytes. Default: where your last read of this job ended."`
	WaitSeconds int    `json:"wait_seconds,omitempty"`
}

type stopInput struct {
	Job string `json:"job" jsonschema:"Job id."`
}

type writeInput struct {
	Path    string  `json:"path" jsonschema:"File, absolute or relative to /workspace/agent. Missing directories are created."`
	Content *string `json:"content,omitempty" jsonschema:"The complete new content. Creates the file or overwrites it."`
	OldText string  `json:"old_text,omitempty" jsonschema:"Instead of content: the exact text to replace. It must occur exactly once in the file."`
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

func newServer(js *jobs, files *transfers, structured bool) *mcp.Server {
	maxWait, err := strconv.Atoi(os.Getenv("MCP_MAX_WAIT_SECONDS"))
	if err != nil || maxWait < 1 || maxWait > defaultWait {
		maxWait = defaultWait
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "workspace", Version: imageVersion}, &mcp.ServerOptions{
		Instructions: instructions(maxWait),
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
		InputSchema:  waitSchema[runInput](fmt.Sprintf("How long to wait for the result, 0 to %d. Default: %d. Use a small number to start a server.", maxWait, maxWait)),
		OutputSchema: runSchema,
		Description: "Run a shell command in the workspace. Returns its output (stdout and stderr together) and exit code. " +
			"If it takes longer than wait_seconds, it goes on as a job and you get a job id for 'output' and 'stop'. " +
			"Processes left in the background (cmd &) also stay until they end, you stop the job, or its time limit passes. " +
			"Long output is cut in the middle; read the rest with 'output'. Also use this to read files (sed -n, rg, head) and list directories.",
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
		InputSchema:  waitSchema[outputInput](fmt.Sprintf("Wait up to this long for the job to end, 0 to %d. Default: 0.", maxWait)),
		OutputSchema: outputSchema,
		Description: "Read the output of a job and see whether it still runs. Without a job id, list all jobs. " +
			"Each call returns up to 24 kB and continues where the last one ended.",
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
		Description:  "Stop a job and every process it started. They get 3 seconds to end by themselves.",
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
		Description: "Write a text file without shell quoting. Give either content (the whole file) or old_text and new_text " +
			"(replace one exact piece of text that occurs once).",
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
		Description: "Copy a file from the workspace to the user's computer, of any type and size. Returns a curl command for you to run " +
			"on the user's computer; the contents do not pass through you. For a folder, pack it with tar first.",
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
		Description: "Copy a file from the user's computer to the workspace, of any type and up to 20 GB. Returns a curl command for you to run " +
			"on the user's computer; the contents do not pass through you.",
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

func instructions(maxWait int) string {
	var found []string
	for _, tool := range []string{"git", "gh", "jq", "yq", "rg", "fd", "make", "just", "tmux", "python3", "uv", "node", "npm", "java", "gradle",
		"kotlin", "go", "cargo", "cc", "duckdb", "sqlite3", "psql", "redis-cli", "kcat", "kubectl", "helm", "curl", "xh", "grpcurl", "oha", "ganda"} {
		if _, err := exec.LookPath(tool); err == nil {
			found = append(found, tool)
		}
	}
	extra := ""
	if open := usableFolders(); len(open) > 0 {
		extra = "The owner also opened these folders to you: " + strings.Join(open, ", ") + ". "
	}
	wait := fmt.Sprintf("%d seconds", maxWait)
	if maxWait == 1 {
		wait = "1 second"
	}
	return "You work in a Linux container, as the user agent without root. Your folder is " + agentFolder + ": keep all your work there; " +
		"it is kept across restarts, and the owner sees it. Your home directory is " + agentHome + ". " +
		extra +
		"You cannot read the owner's other files, and /tmp is closed to you: use $TMPDIR. " +
		"Install tools with uv tool install, npm install -g, go install, or cargo install: they go to your home directory and are on your PATH, " +
		"as is " + agentHome + "/.local/bin for other programs. " +
		"Commands that take longer than " + wait + " become jobs; see 'run'. " +
		"A file that the owner made may be read-only for you; work on a copy. " +
		"Tools in this image: " + strings.Join(found, ", ") + "."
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
