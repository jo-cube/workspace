# Work with an agent

Once a client is [connected](mcp-clients.md), it can use the tools described
here. They act in the workspace, while the client's own shell acts on your
laptop, so it can help to say in a request which of the two you mean.

## Commands and jobs

| Tool | What it does |
| --- | --- |
| `run` | Runs a command in a Bash login shell, optionally with input and a working directory. Output combines stdout and stderr |
| `output` | Lists jobs, or reads the output of one job by its ID. An offset counts bytes from the start, or from the end if it is negative |
| `stop` | Ends a job, including its background processes. They get three seconds before they are forced to stop |
| `write` | Writes a text file, or replaces an exact string that occurs once in a regular file of at most 10 MiB |
| `upload`, `download` | Return a [transfer command](#move-files) to run on the laptop |

Relative paths start at `/workspace/agent`. Each command is a job with an ID. It
can continue after the call has returned, and the ID is then the way to follow
it. Background processes keep a job alive even when its shell has ended. An
image can also contain [guides](architecture.md#mcp-guides) that the agent reads
for help with its tools.

If the connection drops before a reply arrives, the command may still be
running, and the server may have advanced the shared read position. Before
anything is repeated, `output` without an ID lists the jobs. With the ID and
`offset=0`, it returns the output from the start.

| Limit | Value |
| --- | --- |
| Wait per call | `wait_seconds`, from 0 up to [`MCP_MAX_WAIT_SECONDS`](settings.md#mcp-access). Values outside that range are adjusted. The default is the maximum for `run` and 0 for `output` |
| Time per job | 1 hour by default, up to 24 hours |
| Output | 24,000 bytes per read. `run` skips the middle of long output. A job that writes more than 50 MiB is stopped |
| History | Up to 100 finished jobs and 500 MiB of their output. A restart of the server ends all jobs and clears the history |
| Concurrency | 20 running jobs. Commands are limited to 2048 processes and threads of the agent's user |
| Size of an MCP request | 8 MiB. Larger files need `upload` |

## Reading jobs from a script

A program that reads jobs can ask for structured results. It sends the header
`Workspace-Results: structured` with each `tools/list` and `tools/call` request
to `/mcp`. Servers that support this list an `outputSchema` for `run`, `output`
and `stop`, and `serverInfo.version` holds the version of the base image, or
`dev` for a build without one.

Successful calls to these three tools then contain `structuredContent` beside
the usual text. Check for RPC errors and `isError` first. A command that exits
with a nonzero code is still a successful call. For `printf '42\n'`, `run` can
return this `structuredContent`:

```json
{
  "job": {"id":"a17bc-7","state":"finished","elapsed_ms":18,"output_bytes":3,"exit_code":0},
  "chunks": [{"start":0,"end":3,"text":"42\n","lossy":false}],
  "next_offset": 3
}
```

**Following the output.** `output` with a job ID returns the same structure.
Append only the first chunk, if there is one. A second chunk, which only `run`
returns, previews the end after a gap. Each reader keeps its own `next_offset`
and passes it as `offset` with every poll or retry. Without it, the server uses
a shared position, which every read moves, even one with an explicit offset.

**Knowing when to stop.** While `next_offset < job.output_bytes`, there is more
to read immediately. After that, poll with a short `wait_seconds` until all
output is read and the state is `finished` or `stopped`. A job that is `running`
or `stopping` can already have the `exit_code` or the `signal` number of its
shell. If neither is present, the outcome is unknown. `stop_reason` is `request`,
`time_limit` or `output_limit`.

**Exact bytes.** Offsets count stored bytes, and `end` is not included. `lossy`
marks text in which invalid or split UTF-8 was replaced. For exact bytes, let the
command write to a file. Two fields report a loss and should reach the user:
`output_incomplete` means that bytes were lost while they were captured, and
`read_error` that `run` couldn't read the log, although it still returns the ID.

**The other replies.** `stop` returns only `job`. Without an ID, `output` returns
`jobs`, a list of entries with `job` and `command_preview`.

## The agent's home

The home directory of the agent is `/workspace/agent/.home`, and you can create
files there in the editor. Its commands run in a login shell, so variables
belong in `.profile`, for example a database host in `PGHOST`. Tools also find
their usual files, such as `.config/kcat.conf` for `kcat`. The group and the
permissions of a file that you add decide whether the agent can read it. The
agent can replace files in any directory it can write to, even read-only ones.

**A login in a file that the agent can read gives the agent that login,** both in
its home and in any folder you share. It is best to create a separate login for
the agent, with read-only access where possible.

For downloads, the agent inherits `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY` and
their lowercase forms from the container environment. Each one is passed on by
itself, even if it is empty. A value that contains `@` may include a login, so
MCP leaves that variable out and logs only its name. Overlay
[shell settings](architecture.md#shell-settings), such as the `proxy.env` of the
enterprise template, can override the inherited values, and the agent's
`.profile` can override them again. `NO_PROXY` should include
`localhost,127.0.0.1`, because otherwise the agent's requests to its own servers
can go to the proxy.

If the image has the tools for it, `uv tool install`, `npm install -g`,
`go install` and `cargo install` put programs into the agent's home, on its
`PATH`. The caches are there too. Temporary files belong in `$TMPDIR`. Java
prints a line about `JAVA_TOOL_OPTIONS`, which sets that directory for it. The
agent can't update the Rust toolchain of the image, but it can install another
one if `RUSTUP_HOME` points to a folder it can write to.

You can edit files in the editor if their group may write to them. They survive
the replacement of the container only on persistent storage.
[Review them before you run them](mcp.md#what-is-not-prevented).

## Share a folder

The agent can use further folders, given as absolute paths **inside the
container**. They have to exist when the container starts. With these
directories mounted, [`config.env`](settings.md#mcp-access) could contain:

```bash
MCP_READ_PATHS='/shared/kafka:/workspace/project'   # read
MCP_WRITE_PATHS='/fast'                             # read and write
```

After you [apply the change](settings.md#where-to-set-values), the server tells
the agent which folders it has. The log and `just start` name any folder that was
left out, with the reason. MCP and the other folders work regardless.

- **Some paths stay closed.** These include `/`, `/workspace` and `/secrets` as a
  whole, `/home/dev`, the configuration file, `/cache`, `/tmp`, `/run` and the
  system directories. Startup also looks for overlaps through parent folders and
  other mounts. Links aren't accepted, so name the folder itself.
- **A folder in `/workspace` or `/secrets` can only be opened for reading.**
  You might later run what the agent changed there, so let it work on a clone
  instead. Git can refuse a repository that belongs to someone else. Reading
  covers everything in the folder, including a `.env` file or the history in
  `.git`.
- **File permissions still apply.** Startup tries to give the agent each empty
  folder in `MCP_WRITE_PATHS`, as it does with `/workspace/agent`. An existing
  `lost+found` doesn't count. In a folder with files, grant the user or group
  `agent` (both 1500) only what it needs, and check the permissions further down
  as well. If a test file can't be written at the top, the log reports the folder
  as readable only.
- **Programs and repositories in a writable folder** may be changed by the agent.
  Review them before you run them, as in `/workspace/agent`.

### A fast disk for DuckDB

With a disk mounted as a volume at `/fast` and `MCP_WRITE_PATHS='/fast'`, the
agent can keep its databases there. For queries that need more than the
available memory, `/workspace/agent/.home/.duckdbrc` can hold these settings,
which the `duckdb` command reads:

```sql
SET temp_directory = '/fast/duckdb';
SET memory_limit = '4GB';
```

The limit should be below the memory of the container. DuckDB installs
extensions in the agent's home.

## Move files

Files move with `curl` on your laptop. When you ask the client to upload or fetch
a file, the server returns a command with a temporary key. Running it is a
separate step from the workspace's tools, because it acts on your laptop. Review
the command first, and then run it yourself or let the client do so in its local
shell. On Windows, the program is `curl.exe`.

An upload looks like this, with the local file in place of `FILE`. It prints
`Stored` and the number of bytes when it is complete.

```text
curl --fail-with-body -sSL -H "Authorization: Bearer file-…" -T "FILE" "https://workspace.example/mcp/file"
```

A download looks like this. **It overwrites a local file with the name after
`-o`.**

```text
curl -fsSL -H "Authorization: Bearer file-…" -o "report.pdf" "https://workspace.example/mcp/file"
```

Before you run either, check that the scheme and host are those of your
workspace, and the destination of a download. The bytes go directly through
`/mcp/file` and not through the model. The command contains the temporary key
instead of `MCP_TOKEN`, but it can appear in the chat or in the shell history,
and anyone who has it can use it.

- **The key** is for one file, one direction and one complete transfer. It is the
  only login that the command needs, so treat an unused command like a password.
  It expires after 10 minutes without a start or a retry, or when the server
  restarts.
- **Paths** lead to regular files in `/workspace/agent` or in the
  [folders you opened](#share-a-folder). An upload needs a writable destination.
  Symbolic links are refused. The agent can pack a folder with `tar` first.
- **An upload** can have up to 20 GiB. The file appears when it is complete, or
  not at all, and replaces an existing one only if the agent asks for that.
- **A download that breaks off** can continue with the same command and `-C -`
  while the key is valid. After that, ask for a new command.
- **What you fetch** comes from the agent. Review a program or document before
  you run or open it on your laptop.
- **Limits.** Up to 10 transfers can run at once, and up to 100 keys can exist,
  including those in use. The server gives up on a transfer that stands still for
  a minute.

[Connection errors](mcp-clients.md#if-it-does-not-connect) also covers proxies
that refuse or interrupt a transfer.

## See what it did

The container log records each call before it runs. With the launcher,
`just logs` shows it, for example:

```text
mcp: run cwd="/workspace/agent" input=0 bytes: "go test ./..."
mcp: write "/workspace/agent/main.go" (312 bytes, replace=false)
mcp: download "/workspace/agent/report.pdf"
mcp: download "/workspace/agent/report.pdf": sent 48213 bytes, up to 48213 of 48213, to "203.0.113.7"
```

The log contains up to the first 4,000 bytes of a command and the size of its
input. The bearer token and transfer keys are masked, but **other secrets in a
command can appear in the log**. It doesn't contain what `write` stored, the
output of a command, or what a script does internally. The address in a transfer
record can be that of a proxy, and repeated failed logins are logged only at a
limited rate. Jobs can't change earlier entries.
