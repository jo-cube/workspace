package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

type jobStatus struct {
	ID          string `json:"id"`
	State       string `json:"state" jsonschema:"running, stopping, finished or stopped. Only the last two are terminal."`
	ElapsedMS   int64  `json:"elapsed_ms"`
	OutputBytes int64  `json:"output_bytes"`
	ExitCode    *int   `json:"exit_code,omitempty" jsonschema:"Shell exit code if known, even while children still run."`
	Signal      int    `json:"signal,omitempty"`
	StopReason  string `json:"stop_reason,omitempty" jsonschema:"request, time_limit or output_limit."`
	Incomplete  bool   `json:"output_incomplete,omitempty"`

	elapsed time.Duration
	detail  string
}

func (j *job) status() jobStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.statusLocked()
}

func (j *job) statusLocked() jobStatus {
	s := jobStatus{ID: j.id, OutputBytes: j.size, StopReason: j.stopped.code, detail: j.stopped.detail, Incomplete: j.incomplete}
	end := j.ended
	if end.IsZero() {
		end = time.Now()
		s.State = "running"
		if s.StopReason != "" {
			s.State = "stopping"
		}
	} else {
		s.State = "finished"
		if s.StopReason != "" {
			s.State = "stopped"
		}
	}
	s.elapsed = end.Sub(j.started)
	s.ElapsedMS = s.elapsed.Milliseconds()
	if j.result != nil {
		if j.result.Signaled() {
			s.Signal = int(j.result.Signal())
		} else if j.result.Exited() {
			code := j.result.ExitStatus()
			s.ExitCode = &code
		}
	}
	return s
}

func (s jobStatus) String() string {
	var text string
	switch {
	case s.StopReason != "":
		text = s.State + ": " + s.detail
	case s.ExitCode != nil:
		text = fmt.Sprintf("exit code %d", *s.ExitCode)
	case s.Signal != 0:
		text = fmt.Sprintf("ended by signal %d (%s)", s.Signal, unix.SignalName(unix.Signal(s.Signal)))
	case s.State == "running":
		text = "running"
	default:
		text = "ended without an exit code"
	}
	if s.State == "running" && (s.ExitCode != nil || s.Signal != 0) {
		text += ", but processes it started still run"
	}
	lost := ""
	if s.Incomplete {
		lost = ", more was lost"
	}
	return fmt.Sprintf("job %s: %s (%.1f s, %d bytes of output%s)", s.ID, text, s.elapsed.Seconds(), s.OutputBytes, lost)
}

type stopResult struct {
	Job jobStatus `json:"job"`
}

type listedJob struct {
	Job            jobStatus `json:"job"`
	CommandPreview string    `json:"command_preview"`
}

type jobList struct {
	Jobs []listedJob `json:"jobs"`
}

func (list jobList) text() string {
	if len(list.Jobs) == 0 {
		return "No jobs."
	}
	var lines []string
	for _, entry := range list.Jobs {
		lines = append(lines, entry.Job.String()+": "+entry.CommandPreview)
	}
	return shorten(strings.Join(lines, "\n"), maxReply)
}

type chunk struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Text  string `json:"text"`
	Lossy bool   `json:"lossy"`
}

type jobRead struct {
	Job        jobStatus `json:"job"`
	Chunks     []chunk   `json:"chunks" jsonschema:"Output in byte ranges [start,end). A second chunk previews the tail."`
	NextOffset int64     `json:"next_offset" jsonschema:"Resume here, even if a tail preview follows."`
	ReadError  string    `json:"read_error,omitempty"`
}

// Take the status, read at most one reply and advance the shared cursor together.
// A run still returns its job ID if the log has already been forgotten.
func (j *job) read(offset *int64, initial bool) jobRead {
	j.mu.Lock()
	defer j.mu.Unlock()
	r := jobRead{Job: j.statusLocked(), Chunks: []chunk{}}
	from := j.cursor
	if initial {
		from = 0
	} else if offset != nil {
		from = *offset
		if from < 0 {
			from = max(j.size+from, 0)
		}
	}
	file, err := os.Open(j.logPath)
	if err != nil {
		r.ReadError = err.Error()
		if errors.Is(err, os.ErrNotExist) {
			r.ReadError = "the output of this job was forgotten"
		}
		return r
	}
	defer file.Close()
	read := func(start, end int64) error {
		if end <= start {
			return nil
		}
		b := make([]byte, end-start)
		if _, err := file.ReadAt(b, start); err != nil {
			return err
		}
		r.Chunks = append(r.Chunks, chunk{start, end, strings.ToValidUTF8(string(b), "\uFFFD"), !utf8.Valid(b)})
		return nil
	}
	next := from + min(max(j.size-from, 0), maxReply)
	if initial && j.size > maxReply {
		next = headReply
		err = read(0, next)
		if err == nil {
			err = read(j.size-(maxReply-headReply), j.size)
		}
	} else {
		err = read(from, next)
	}
	if err != nil {
		r.ReadError = err.Error()
		r.Chunks = []chunk{}
		return r
	}
	r.NextOffset = next
	j.cursor = next
	return r
}

func (r jobRead) text(initial bool) string {
	state := r.Job.String()
	if r.ReadError != "" {
		return state + "\n" + r.ReadError
	}
	first := chunk{Start: r.NextOffset}
	if len(r.Chunks) > 0 {
		first = r.Chunks[0]
	}
	if initial {
		text := state + "\n" + first.Text
		if len(r.Chunks) == 2 {
			tail := r.Chunks[1]
			text += fmt.Sprintf("\n[… %d bytes left out; read them with output job=%s offset=%d …]\n%s", tail.Start-first.End, r.Job.ID, first.End, tail.Text)
		}
		return text
	}
	more := ""
	if r.NextOffset < r.Job.OutputBytes {
		more = fmt.Sprintf("\n[… %d bytes more; call output again …]", r.Job.OutputBytes-r.NextOffset)
	}
	return fmt.Sprintf("%s\nbytes %d to %d:\n%s%s", state, first.Start, r.NextOffset, first.Text, more)
}
