# Agents over MCP

Through the [Model Context Protocol](https://modelcontextprotocol.io/) (MCP), a
client on your laptop can run **any shell command** in the workspace, as the
user `agent`. Everyone who has the token shares that user, its files and the
network of the container. MCP is off by default.

The agent has a user and a folder of its own, and the kernel restricts which
other files it can open. That separation has limits, which are listed under
[What is not prevented](#what-is-not-prevented). The most important one is that
a debugger or a notebook that you open can give the agent your editor session
and root access. Read that section before you decide.

Two more guides cover [clients and connection errors](mcp-clients.md) and the
[tools, their limits and file transfers](mcp-tools.md).

## Switch it on and off

MCP needs an [image that includes it](images.md#which-tag), a browser login and
a token. The [Docker example](../README.md#getting-started) already has a
suitable password and a volume for `/workspace`. From the same directory, these
commands add a token. Run them only once, because each run appends another one.

```bash
export WORKSPACE_MCP_TOKEN="$(openssl rand -hex 32)"
printf 'MCP_TOKEN=%s\n' "$WORKSPACE_MCP_TOKEN" >> my-workspace-config/config.env
docker restart my-workspace
docker logs --since 1m -f my-workspace
```

With Compose or on a server, set a [browser login and a different token](settings.md#mcp-access)
in the mounted configuration or in the container environment, and
[apply the change](settings.md#where-to-set-values). `openssl rand -hex 16` and
`openssl rand -hex 32` generate suitable values. The login matters even behind a
proxy that has its own, because the agent can try passwords from inside the
container. A folder mounted from macOS also needs [a volume](#macos).

The log then says `MCP is on at /mcp`, or `MCP is off:` with the reason. The
reason `MCP_TOKEN is unset or empty` is normal and appears only in the log. If
you set a token and MCP still can't start, `just start` shows the reason too. A
working editor doesn't mean that MCP is on.

The next step is to [connect a client](mcp-clients.md), in the same shell. As a
first test, ask it to run `id -un && pwd` with the workspace's `run` tool. The
answer is `agent` and `/workspace/agent`.

To switch MCP off, remove `MCP_TOKEN` from the environment and from
`config.env`, and apply the change. If the token may have leaked, replace it and
update your client. A restart ends all jobs and makes transfer keys invalid, but
files on persistent storage stay.

## What is not prevented

### Ways to your session and to root

- **Programs you start on a port without a login,** such as a development
  server, a debugger or a database. The agent can connect to them. **Through a
  debugger, for example `node --inspect`, it can run code as you and then become
  root.** While an agent that you don't trust is at work, switch MCP off or don't
  debug.
- **Files it wrote that you run later.** These include scripts, build files, Git
  hooks and editor tasks, so review them first. Git normally refuses to open the
  agent's repositories as you ("dubious ownership"), because their configuration
  can run commands. Keep that protection: don't add them to `safe.directory`,
  but clone them to a folder of your own.
- **Notebooks it wrote that you open in the editor.** In a folder that you
  trust, their stored output runs scripts with your session, which can become
  root. The same goes for editor extensions that show HTML files with their
  scripts. When the editor asks, trust your projects one by one and leave
  `/workspace` itself untrusted. JupyterLab doesn't run the stored output of a
  notebook unless you trust the notebook.

### Network and identity

- **Network.** The agent reaches whatever the container reaches, including
  internal services, and it can send out anything it can read. It doesn't need
  your logins to use a service that trusts the container's network.
- **Workload identity.** The agent can reach cloud metadata, and services on
  `127.0.0.1` that the platform exposes to the container. A local service
  discovery agent may act as the workload for any caller on loopback, without a
  credential. Ask the operator of the platform to remove identities that aren't
  used and to require credentials that the agent can't read. If you can't trust
  the agent with the access that remains, keep MCP off.
- **Reading along in JupyterLab.** Notebook kernels publish the code that you
  run and its output on ports inside the container, without a login. The agent
  can read both. It still needs a key to execute code through the kernel.

### Standing in for a service, or blocking it

- **Port 8080 while Caddy is down.** The agent can't send a stop signal to
  Caddy. Should Caddy crash, the agent can answer in its place, for example with
  a false login page, until the supervisor restarts Caddy. If Caddy's startup
  script then finds the port taken, it tries to kill all programs of the agent.
- **A service that your own image adds behind Caddy on a TCP port.** While it is
  down, the agent can answer in its place. A [Unix socket](architecture.md#route)
  avoids this.
- **Delaying a login to the editor.** The login form limits wrong tries for
  everyone together, and the agent can use them up. The form then refuses the
  right password too, until a minute after the agent stops. A session that is
  already open continues.
- **Stopping its own server.** The server restarts by itself. If the agent
  freezes it instead, the container becomes unhealthy and needs a restart.
- **Use of CPU, memory and disk.** You share the limits of the container. If
  memory runs out, the server tries to have the agent's processes killed first,
  which doesn't guarantee that yours survive.

### Files and names

- **Shared memory in `/dev/shm`.** Only file permissions protect what is there.
- **Emptying world-writable files built into the image.** With Landlock 3 or
  newer, the kernel refuses the call, but the overlay file system can already
  have discarded the contents. This particular risk doesn't apply to files in
  volumes, or to files written since the container was created. Don't build files
  with mode `0666` or `0777` into an image.
- **Names and settings that every user may see.** These include the command
  lines of your processes, file names in `/etc/workspace`, whether a path exists,
  and readable files in `/etc` and `/opt`.

## Forwarded ports

The editor can show a program that listens on a port, at `/code/proxy/<port>/`
or `/code/absproxy/<port>/`. Such a page shares the origin of the editor. If the
agent serves it, a script on the page could use your editor session and become
root. While MCP is on, Caddy therefore applies three restrictions, which affect
your own applications on these ports as well.

- **Pages there run no scripts and send no forms.** Caddy adds
  `Content-Security-Policy: sandbox`. The first request still reaches the
  program, so simple [login callbacks](tools.md#logins-that-open-a-browser) can
  work.
- **Some response headers are removed.** These are `Set-Cookie`,
  `Clear-Site-Data`, `Service-Worker-Allowed`, `Strict-Transport-Security`,
  `Alt-Svc`, `NEL`, `Report-To`, `Reporting-Endpoints` and `WWW-Authenticate`.
  They act on the whole address, or ask for a password in the editor's name. An
  application whose login needs one of them doesn't work there.
- **Programs there receive no cookies and no `Authorization` header.** The
  browser would otherwise send all its cookies for this address, such as one
  from a company sign-in, and a proxy in front of the workspace might add a
  login.

The check covers every path under `/code/` that contains `/proxy` or
`/absproxy`, in any letter case, and so also matches some other paths.

`WORKSPACE_ALLOW_PORT_SCRIPTS=true` lifts all three restrictions once you
[apply the change](settings.md#where-to-set-values). Pages then run scripts, send
forms and use cookies as they do without MCP. **A page that the agent serves, or
puts in the place of a stopped application, can then control the editor and
become root if you open it.** The log says when the setting is in effect.

## What it cannot reach

Linux Landlock restricts which files the server and its children can open, and a
second set of restrictions applies to each job. Landlock needs Linux 5.13 or
newer and has to be enabled there. Without it, or if one of the checks at startup
fails, MCP stays off. The container needs no additional capability.

| Protected by default | How |
| --- | --- |
| Your other projects, `/home/dev`, `/cache`, `/tmp`, the contents of the configuration and private runtime files | Jobs can work in `/workspace/agent` and in the agent's own temporary directory. You control [additional folders](#open-more-folders-to-it). Jobs can read tools and system files, including the accessible parts of `/usr`, `/opt`, `/etc`, `/proc` and `/sys`. Under `/dev`, the permissions of a device still matter |
| Root privileges | `agent` has no `sudo` privileges. Its programs can't gain privileges directly |
| Browser services | Their sockets exclude `agent`, and through Caddy it needs the login. The [exceptions above](#what-is-not-prevented) matter even with a strong password |
| The environment of your processes | A separate Linux user, and a [clean environment](mcp-tools.md#the-agents-home) at the start, with selected settings passed through |
| MCP token | At startup, the server receives a hash to check incoming tokens. Jobs don't inherit the token |

The server also blocks `keyctl` on all kernels, because of a
[way around Landlock on unpatched systems](https://ubuntu.com/security/CVE-2024-42318).

## Open more folders to it

`MCP_READ_PATHS` and `MCP_WRITE_PATHS` open further folders, for example a
project to read or a fast disk. Before you open one, check it for credentials,
for history and for files that you might run later.
[Share a folder](mcp-tools.md#share-a-folder) describes the rules and an example.

## Move files

Files move between your laptop and the workspace with a one-time key and `curl`,
without passing through the model. [Move files](mcp-tools.md#move-files)
describes how, and what to check before you run the command on your laptop.

## Older kernels

Before version 3 (Linux 6.2), Landlock doesn't stop a program from emptying a
file. The server then blocks `truncate`, `openat2` and attempts to open a file
with `O_TRUNC` without write access. Version 1 (Linux 5.13 to 5.18) also refuses
to move a file into another directory. The startup log names these two versions
when it finds them, and `/scripts/doctor.sh` in the editor's terminal shows the
version at any time. Distributions may add a newer Landlock to an older kernel.

GNU `tar`, uv, cargo, Git and many other programs need those calls. On these
kernels, the agent's programs therefore load a small library,
[`compat.c`](../mcp/compat/compat.c), which does the same work with calls that
are allowed. For example, it moves a file by copying it. This is enough for the
bundled package managers but has limits:

| Landlock | Fails | Instead |
| --- | --- | --- |
| 1 and 2 (Linux 5.13 to 6.1) | 32-bit programs, `io_uring` | Native 64-bit programs and conventional I/O |
| | Programs built with `-fsanitize=address` | Set `ASAN_OPTIONS=verify_asan_link_order=0` |
| | The calls above in programs that don't load the library, including statically linked ones, such as most programs written in Go, and those started with an empty environment | `tar`, `mv` |
| 1 (Linux 5.13 to 5.18) | Hard links between directories, such as `git clone --local`, with "Invalid cross-device link" | Copy the files, or use `git clone --no-local` |

On version 1, moving a large folder takes as long as copying it, and a program
that still writes to a file while it is moved loses what it writes.

"Operation not permitted" from a hard link has a different cause. Usually the
file belongs to another user, and `git clone --no-local` avoids that too.

## macOS

Some mounts from macOS treat every user as the owner of every file. MCP needs
files that really belong to `agent`, so it stays off when ownership isn't
recorded. The [Docker example](../README.md#getting-started) already uses a
volume for `/workspace`. For the main Compose launcher, this line in `.env` gives
the agent's folder a volume of its own at the next `just start`:

```dotenv
COMPOSE_FILE=compose.yaml:compose.mcp.yaml
```

The volume hides any files that are already in `./workspace/agent` from the
container. New files are visible in the editor but not in Finder, and
`just reset` deletes the volume. The enterprise template has
[its own instructions](../templates/enterprise/docs/configuration.md#agents-over-mcp).

On such a mount, the agent can still change the permissions of another file in
`/workspace` if it knows the path, even where it can't read or change the
contents.

## Forbid it in a downstream image

Without the server in the image, no setting can start it:

```dockerfile
RUN rm /usr/local/libexec/workspace-mcp
```
