# Agents over MCP

An agent on your laptop, such as Claude Code or Codex, can run commands in the
workspace over [MCP](https://modelcontextprotocol.io). It works as its own user,
`agent`, in its own folder, `/workspace/agent`, and cannot reach your files,
logins, editor, or root. It may run any command there; what is restricted is who
it is. MCP is off unless you set a token.

## Switch it on and off

1. Set a login for the browser applications. `PASSWORD` and `JUPYTER_TOKEN` need at least
   20 characters, for example from `openssl rand -hex 16`: the agent could open your editor
   from inside the container and work as you, and can try out short ones there.
   `HASHED_PASSWORD` is accepted as it is, so choose a long password yourself.
2. Set `MCP_TOKEN` to at least 32 random characters, for example from
   `openssl rand -hex 32`: letters, digits, and `. _ ~ + / = -`. Like the other credentials, it can be in the
   environment or in [`config.env`](local-development.md#authentication).
3. On macOS, give the agent's folder [a volume](#macos).
4. Restart the container.

The log then says `MCP is on at /mcp`, or `MCP is off:` and the reason; `just start`
prints the reason too. The rest of the workspace starts either way.

A client needs the address `https://<workspace>/mcp` (with `just start`,
`http://localhost:8080/mcp`) and the header `Authorization: Bearer <token>`.
Use HTTPS beyond your own machine: the token is sent with every request.
[Connect a client](mcp-clients.md) has the commands for Claude Code, Codex, Antigravity,
OpenCode, and Pi.

To switch MCP off, remove `MCP_TOKEN` and restart. If someone else may have the
token, change it and restart. The token opens only `/mcp`, and no other
credential opens `/mcp`.

## What the agent can do

| Tool | Does |
|------|------|
| `run` | Runs a shell command. After 50 seconds it continues as a job |
| `output` | Lists jobs, or reads the output of one |
| `stop` | Ends a job and every process it started |
| `write` | Writes a file, or replaces one piece of text in it |
| `upload` | Returns a command that sends a file from the laptop to the workspace |
| `download` | Returns a command that fetches a file from the workspace |

| Limit | Value |
|-------|-------|
| Time per job | 1 hour, or what the agent asks for, up to 24 hours |
| Output per job | 50 MB, then the job is stopped |
| Jobs at once | 20 |
| Processes and threads | 2048 |

Jobs end when the MCP server or the container restarts. Files in
`/workspace/agent` stay, including the agent's home directory,
`/workspace/agent/.home`.

**Languages and tools:** the agent uses everything in the image. Package caches and
what it installs with `uv tool`, `npm -g`, `go install`, or `cargo install` go to its home
directory, and the programs are on its `PATH`. Temporary files go to `$TMPDIR`; Java
says so in a line about `JAVA_TOOL_OPTIONS`. The Rust toolchain of the image is
read-only: for another one, the agent sets `RUSTUP_HOME` to a folder of its own.

**Sharing files:** you can open and edit the agent's files in the editor. It can
read what you put into its folder, but works on a copy: directories that you
created are read-only for it.

## Move files

Ask the agent on your laptop to send a file to the workspace or to fetch one. The tools
`upload` and `download` return a `curl` command, which the agent runs in the laptop's shell
(on Windows, as `curl.exe`). Files of any type go through, up to 20 GB for an upload; neither
their contents nor `MCP_TOKEN` pass through the model.

- **The command has a key** for one file, one direction, and one complete transfer. The key
  expires after 10 minutes without a transfer and when the MCP server restarts. It is the
  only login that the command needs, so treat an unused command like a password.
- **Paths:** files in `/workspace/agent` and the [folders that you open](#open-more-folders-to-it),
  for an upload only those that the agent may write to. Links are refused. For a folder,
  the agent packs it with `tar` first.
- **An upload** appears when it is complete, or not at all. It replaces an existing file only if
  the agent asks for that.
- **A download that breaks off** continues with the same command and `-C -`.
- **An agent made what you fetch.** Look at a program or document from the workspace before you
  run or open it on the laptop.
- **Limits:** 10 transfers at once, and 100 commands waiting. A transfer ends after a minute
  without data.

Behind a proxy:

- **The address in the command** is the one that your client used. If it starts with `http`
  instead of `https`, the proxy does not send `X-Forwarded-Proto`.
- **A limit on the size of a request** (status 413) stops large uploads. The agent can split the
  file on the laptop (`split -b 500m`), upload the parts, and join them with `cat` in the workspace.
- **A limit on the duration** breaks off long transfers. Downloads can continue; split uploads.

## Open more folders to it

Two variables name more folders, in the environment or in
[`config.env`](local-development.md#authentication), several separated by colons:

```bash
MCP_READ_PATHS='/shared/kafka:/workspace/project'   # read
MCP_WRITE_PATHS='/fast'                             # read and write
```

Restart the container after a change. The agent learns from the server which folders it
has. The log and `just start` say which ones were left out, and why; MCP and the other
folders work all the same.

- **Not possible:** `/`, `/workspace` and `/secrets` as a whole, `/home/dev`, the
  configuration file, `/cache`, `/tmp`, `/run`, and system directories, also when a
  folder only contains one of them or shows the same files from another mount. Name
  the folder itself, not a link to it.
- **A folder in `/workspace` or `/secrets`** can be opened for reading. Everything in
  it counts, such as a `.env` file or the history in `.git`. It cannot be opened for
  writing, because you would later run what the agent changed; let it work on a clone.
  Git asks the agent to confirm that it trusts your repository, with the command that it
  prints.
- **File permissions still apply,** and the server changes them only for an empty folder
  in `MCP_WRITE_PATHS`: that becomes the agent's, like `/workspace/agent`. If a folder has
  files, make it readable or writable for the user or group `agent` (both 1500) yourself.
- **Programs and repositories in a folder that the agent can write to** may be changed by
  it. Review them before you run them, as in `/workspace/agent`.

### A fast disk for DuckDB

Mount the disk as a volume, for example at `/fast`, and set `MCP_WRITE_PATHS='/fast'`.
The agent can keep its databases there. For queries that need more than the memory, put
this in `/workspace/agent/.home/.duckdbrc`, which the `duckdb` command reads:

```sql
SET temp_directory = '/fast/duckdb';
SET memory_limit = '4GB';
```

Set the limit below the container's memory. DuckDB installs extensions in the agent's home.

## Settings and logins of its own

The agent's home is `/workspace/agent/.home`, and you can create files there in the
editor. Its commands run in a login shell, so variables go into `.profile`, for example
`export PGHOST=...`. Tools find their usual files, for example `kcat` its
`.config/kcat.conf`. The agent must be able to read a file that you create
(`chmod 640`), and can replace it. Folders that you create there are read-only for it.

**A configuration that contains your login gives the agent that login,** in its home as
much as in a folder that you open. It can read the password and use it for everything
that it allows. Create a separate login for the agent, read-only where possible.

## Forwarded ports

The editor shows a program that listens on a port under `/code/proxy/<port>/` and
`/code/absproxy/<port>/`, on its own address. That program can be one of the agent, and a
script in its page could use the editor with your session, and become root. While MCP is on:

- **Pages there run no scripts and send no forms.** This includes your own web apps. Every
  request still reaches the program, so
  [logins that end at `localhost`](tools.md#logins-that-open-a-browser) work.
- **Response headers that act on the whole address are removed:** `Set-Cookie`,
  `Clear-Site-Data`, `Service-Worker-Allowed`, `Strict-Transport-Security`, `Alt-Svc`, `NEL`,
  `Report-To`, and `Reporting-Endpoints`. So is `WWW-Authenticate`, which would ask for a
  password in the editor's name. An app whose login needs one of them does not work there.

To lift both, set `WORKSPACE_ALLOW_PORT_SCRIPTS=true`, in the environment or in
[`config.env`](local-development.md#authentication), and restart the container. Pages then
run scripts, send forms, and set cookies as without MCP. **A page that the agent serves, or
puts in the place of a stopped app, can then control the editor and become root if you open
it.** The log says when the setting is in effect.

## What it cannot reach

| Not reachable | Because |
|---------------|---------|
| Contents of `/home/dev`, `/cache`, `/tmp`, `/run`, `/etc/workspace`, and everything else in `/workspace` | The server locks itself and all its commands into a list of allowed paths with Landlock, a Linux kernel feature. Outside `/workspace/agent` and the [folders that you open](#open-more-folders-to-it), it can read system directories and tools (`/usr`, `/opt`, the rest of `/etc`) |
| root | `agent` has no sudo, and programs cannot gain privileges |
| The editor and JupyterLab | They ask for a login that the agent does not have and cannot guess, and only Caddy can connect to them |
| Your processes and their environment, the container's variables | Another user; its commands start with a clean environment |
| The token | The server keeps only a hash of it |

MCP stays off if any of this cannot be guaranteed, for example when the kernel
has no Landlock. It needs Linux 5.13 or newer with Landlock switched on; no extra
capability or container option. The agent's programs cannot use `keyctl`, because it
takes off Landlock on kernels without the [fix of 2024](https://nvd.nist.gov/vuln/detail/CVE-2024-42318).

### Older kernels

Before version 3 (Linux 6.2), Landlock does not stop a program from emptying a
file. The server then also refuses the system calls that could do it. Version 1
(Linux 5.13 to 5.18) refuses to move a file into another directory. The promise about
your files is the same. The log names the version when MCP starts.

GNU `tar`, uv, cargo, Git, and many others need those calls. On these kernels, the
agent's programs therefore load a small library,
[`compat.c`](../mcp/compat/compat.c), that does the same with calls that are allowed:
it moves a file by copying it. All languages and package managers of the image work
with it. What remains:

| Landlock | Fails | Instead |
|----------|-------|---------|
| 1 and 2 (Linux 5.13 to 6.1) | 32-bit programs, `io_uring` | |
| | Programs built with `-fsanitize=address` | Set `ASAN_OPTIONS=verify_asan_link_order=0` |
| | The calls above in programs that do not load the library: statically linked ones, such as most written in Go, and those started with an empty environment | `tar`, `mv` |
| 1 (Linux 5.13 to 5.18) | Hard links between directories, such as `git clone --local` | Copies; `git clone` without `--local` |

On version 1, moving a large folder takes as long as copying it, and a program that
still writes to a file while it is moved loses what it writes.

Distributions may add a newer Landlock to an older kernel; its version counts, not
the kernel's.

## What is not prevented

- **Network.** The agent reaches whatever the container reaches, including
  internal services, but without your logins.
- **An identity that the platform gives to the container** over the network, such
  as a cloud metadata address. Ask for a container without one.
- **Programs you start on a port without a login**, such as a development server, a
  debugger, or a database. The agent can connect to them. **Through a debugger, for example
  `node --inspect`, it can run code as you and then become root.** Switch MCP off, or do not
  debug, while an agent that you do not trust is at work.
- **Files it wrote that you run later**: scripts, build files, Git hooks, editor
  tasks. Review them first. Git refuses to work in the agent's repositories as
  you ("dubious ownership"), because their configuration can run commands. Keep it
  that way: do not add them to `safe.directory`. Clone them to a folder of your own.
- **Notebooks it wrote that you open in the editor.** In a folder that you trust, their stored
  output runs scripts with your session, which can become root. The same goes for editor
  extensions that show HTML files with their scripts. When the editor asks, trust your
  projects one by one, not `/workspace` as a whole. JupyterLab does not run the stored output
  of a notebook unless you trust the notebook.
- **Reading along in JupyterLab.** Notebook kernels publish the code that you run and its output
  on ports inside the container, without a login. The agent can read that, but cannot run
  anything there.
- **Delaying a login to the editor.** The login form limits wrong tries for everyone together,
  and the agent can use them up. Then it refuses the right password too, until a minute after
  the agent stops. A session that is open continues.
- **Port 8080 while Caddy is down.** The agent cannot stop Caddy. Should Caddy crash, the agent
  can answer in its place, for example with a false login page, until Caddy starts again a few
  seconds later and ends the agent's programs.
- **A service that your own image adds behind Caddy on a TCP port.** While it is down, the agent
  can answer in its place. Use a [Unix socket](architecture.md#route).
- **Shared memory** in `/dev/shm`: only file permissions protect what is there.
- **Emptying a file of the image that every user may write to,** with Landlock 3 or
  newer: the kernel refuses the call, but its overlay file system has already dropped the
  contents. Files in volumes and those written since the container was created are safe.
  Do not build files with mode `0666` or `0777` into an image.
- **Names and settings that every user may see:** the command lines of your
  processes, file names in `/etc/workspace`, whether a path exists, and readable
  files in `/etc` and `/opt`.
- **Use of CPU, memory, and disk.** You share the container's limits. If memory runs
  out, the kernel ends the agent's processes first.
- **Stopping its own server.** It restarts by itself. If the agent freezes it
  instead, the container becomes unhealthy; restart the container.

## See what it did

Every call is in the container log before it runs (`just logs`):

```text
mcp: run cwd="/workspace/agent" input=0 bytes: "go test ./..."
mcp: write "/workspace/agent/main.go" (312 bytes, replace=false)
mcp: download "/workspace/agent/report.pdf"
mcp: download "/workspace/agent/report.pdf": sent 48213 bytes, up to 48213 of 48213, to "203.0.113.7"
```

The log has commands, which the agent cannot change or delete, but not file
contents or what a script does inside. Transfers also have a line when they end, with the
address that connected to the container, which can be your proxy. Failed logins are logged too.

## macOS

In a folder mounted from macOS, every user counts as the owner of every file, so
the agent's files could not be told from yours. MCP stays off until
`/workspace/agent` is a volume. With our Compose file, put this in `.env`:

```dotenv
COMPOSE_FILE=compose.yaml:compose.mcp.yaml
```

You see the folder in the editor, but not in Finder. `just reset` deletes the volume.

One gap remains there: the agent cannot read or change your other files in
`/workspace`, but it can change the permissions of one whose path it knows.

## Forbid it in a downstream image

Remove the server, and no setting can switch MCP on:

```dockerfile
RUN rm /usr/local/libexec/workspace-mcp
```
