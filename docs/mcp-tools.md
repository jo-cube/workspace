# Work with an agent

[Enable MCP](mcp.md#switch-it-on-and-off) and [connect a client](mcp-clients.md).
Ask the client to use the workspace tools for these tasks. Its own shell
runs on your laptop.

## Commands and jobs

| Tool | What to ask for |
| --- | --- |
| `run` | Run a Bash login shell command. Supply input or a working directory if needed. Output combines stdout and stderr |
| `output` | List jobs, or give a job ID to read more output. An offset counts bytes from the start, or from the end if negative |
| `stop` | End a job including background processes. It gives them three seconds before forcing a stop |
| `write` | Write a text file, or replace an exact string that occurs once in a regular file of at most 10 MiB |
| `upload`, `download` | Get a [transfer command](#move-files) to run on the laptop |

Relative paths start at `/workspace/agent`. A command can continue after
the call returns. Use its job ID to follow it. Background processes keep
the job alive even when the shell exits. For help specific to the image,
see [MCP guides](architecture.md#mcp-guides).

If the connection drops before you get a reply, the command may still
run and the server may have advanced the shared read position. List jobs
with `output` before retrying. To recover the reply, give `output` the
job ID and `offset=0`.

| Limit | Value |
| --- | --- |
| Wait per call | `wait_seconds` is clamped to 0 through [`MCP_MAX_WAIT_SECONDS`](settings.md#mcp-access). Defaults to that cap for `run` and 0 for `output` |
| Time per job | 1 hour by default, up to 24 hours |
| Output | 24,000 bytes per read. `run` skips the middle of long output. The server stops a job above 50 MiB |
| History | Up to 100 finished jobs and 500 MiB of finished output. Restarting the server ends jobs and clears history |
| Concurrency | 20 running jobs. Commands have a 2048 process and thread limit for the agent user |
| MCP request body | 8 MiB. Use `upload` for large files |

## Reading jobs from a script

Send `Workspace-Results: structured` on each `tools/list` and `tools/call`
request to `/mcp`. The server reports the base image version in
`serverInfo.version` (`dev` for an unversioned build). Check for `outputSchema` on `run`, `output` and `stop`.
Successful calls to those tools add `structuredContent` alongside the
usual text. Check for RPC errors and `isError` first. A command that exits
with a nonzero code is still a successful call. For example, `printf '42\n'`
can give this `structuredContent` from `run`.

```json
{
  "job": {"id":"a17bc-7","state":"finished","elapsed_ms":18,"output_bytes":3,"exit_code":0},
  "chunks": [{"start":0,"end":3,"text":"42\n","lossy":false}],
  "next_offset": 3
}
```

- `output` with a job ID has the same shape. Append only the first chunk,
  if any. A second chunk from `run` previews the tail after a gap. Save
  `next_offset` per reader and pass it as `offset` on every poll or retry.
  Omitting it uses a shared cursor that even explicit reads move.
- While `next_offset < job.output_bytes`, read again immediately. Otherwise
  poll with a short `wait_seconds` until both drained and `finished` or
  `stopped`. A `running` or `stopping` job can already have a shell
  `exit_code` or `signal` number. If neither is present, the outcome is
  unknown. A `stop_reason` is `request`, `time_limit` or `output_limit`.
- Offsets count stored bytes, with `end` excluded. `lossy` marks invalid
  or split UTF-8 replaced in the text. For exact bytes, redirect to a file.
  Report `output_incomplete` (bytes lost during capture) or `read_error`
  (`run` could not read the log but still gives the ID).
- `stop` returns just `job`. Without an ID, `output` returns `jobs`, an
  array of entries with `job` and `command_preview`.

## The agent's home

The agent's home is `/workspace/agent/.home`, and you can create files there in the
editor. Its commands run in a login shell, so variables go into `.profile`, for example a database
host in `PGHOST`. Tools can read their usual files, such as `.config/kcat.conf`
for `kcat`. Check group ownership and permissions on files you add. The agent can
replace files in a directory it can write to, even read-only files.

For downloads, the agent inherits `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`
and their lowercase forms from the container environment. Each passes
through independently, even when empty. A value containing `@` may include
credentials, so MCP skips that variable and logs only its name.
[Shell settings](architecture.md#shell-settings) such as the enterprise
template's `proxy.env` can override inherited values. The agent's
`.profile` can override them again.

**A login in a readable file gives the agent that login.** This applies
both in its home and in any folder you share. Create a separate login for the agent, read-only where possible.

On images with the corresponding tools, `uv tool install`, `npm install -g`,
`go install` and `cargo install` put programs in the agent's home and on its
`PATH`. Its caches also live there. Use `$TMPDIR` for temporary files.
Java prints a line about `JAVA_TOOL_OPTIONS` because the launcher sets its
temporary directory. For another Rust toolchain, point `RUSTUP_HOME` to
a writable folder. The agent cannot update the image toolchain.

You can edit group-writable files in the editor. Files survive a container
replacement only on persistent storage. [Review files before running them](mcp.md#what-is-not-prevented).

## Share a folder

Choose existing absolute paths **inside the container**. For example, with
these directories mounted, put the following in [`config.env`](settings.md#mcp-access).

```bash
MCP_READ_PATHS='/shared/kafka:/workspace/project'   # read
MCP_WRITE_PATHS='/fast'                             # read and write
```

[Apply the change](settings.md#where-to-set-values). The agent learns from the server which folders it
has. The log and `just start` say which ones were left out and why. MCP and the other
folders work all the same.

- **Protected paths include** `/`, `/workspace` and `/secrets` as a whole, `/home/dev`, the
  configuration file, `/cache`, `/tmp`, `/run`, and system directories. Startup also
  checks for overlaps through parent folders and other mounts. Name
  the folder itself, not a link to it.
- **A folder in `/workspace` or `/secrets`** can be opened for reading. Everything in
  it counts, such as a `.env` file or the history in `.git`. It cannot be opened for
  writing, because you might later run what the agent changed. Let it work on a clone.
  Git can refuse a repository owned by someone else.
- **File permissions still apply.** Startup tries to give the agent each empty
  write folder (ignoring `lost+found`), like `/workspace/agent`. For a populated
  folder, grant only the needed permissions to user or group `agent` (both
  1500). If a write test in the top directory fails, the server can report it
  as read-only. Check permissions below it too.
- **Programs and repositories in a folder that the agent can write to** may be changed by
  it. Review them before you run them, as in `/workspace/agent`.

### A fast disk for DuckDB

Mount the disk as a volume, for example at `/fast`, and set `MCP_WRITE_PATHS='/fast'`.
The agent can keep its databases there. For queries larger than memory, put
these settings in `/workspace/agent/.home/.duckdbrc`, which the `duckdb` command reads.

```sql
SET temp_directory = '/fast/duckdb';
SET memory_limit = '4GB';
```

Set the limit below the container's memory. DuckDB installs extensions in the agent's home.

## Move files

Ask your client to upload or fetch a file. Review the returned `curl`
command before running it on your laptop (`curl.exe` on Windows).
For upload, replace `FILE` with the local path. Look for `Stored` and
the byte count. For download, check the destination after `-o`. **It
overwrites a local file of that name.** Verify the host and scheme too.

The transfer itself sends bytes directly over `/mcp/file`, outside the
model. The command contains a temporary key instead of `MCP_TOKEN`.
It can appear in chat or shell history. Anyone with it can use it.

- **The command has a key** for one file, one direction, and one complete transfer. The key
  expires after 10 minutes waiting to start or retry, or when the server restarts. It is the
  only login that the command needs, so treat an unused command like a password.
- **Paths.** Choose regular files in `/workspace/agent` and the [folders that you open](#share-a-folder).
  Uploads need a writable destination. Symbolic links are refused. For a folder,
  the agent packs it with `tar` first.
- **An upload** of up to 20 GiB appears when it is complete, or not at all. It replaces an existing file only if
  the agent asks for that.
- **A download that breaks off** can resume with the same command and `-C -`
  if the key is still valid. Otherwise ask for a new command.
- **Check what you fetch.** Review an agent's program or document before
  you run or open it on the laptop.
- **Limits.** Up to 10 transfers can run at once and 100 keys can be live,
  including active ones. The server times out stalled reads or writes after a minute.

For a proxy error or an interrupted upload, see
[connection and transfer errors](mcp-clients.md#if-it-does-not-connect).

## See what it did

Look in the container log (`just logs` with the launcher). The server
records calls before running them. For example, you might see

```text
mcp: run cwd="/workspace/agent" input=0 bytes: "go test ./..."
mcp: write "/workspace/agent/main.go" (312 bytes, replace=false)
mcp: download "/workspace/agent/report.pdf"
mcp: download "/workspace/agent/report.pdf": sent 48213 bytes, up to 48213 of 48213, to "203.0.113.7"
```

The server logs up to the first 4,000 bytes of a command, plus the input size.
It masks the bearer token and transfer keys, but **other secrets in
commands can appear in logs**. It doesn't log `write` contents, command
output or what a script does internally. Jobs cannot edit earlier container
log entries. Transfer records can show the proxy's address. Repeated
failed logins are rate-limited in the log.
