# Agents over MCP

MCP lets a client on your laptop run **any shell command** as `agent` in
the workspace. Everyone with the token shares that user, its files and
the container's network. MCP is off by default.

Read [what is not prevented](#what-is-not-prevented) before you decide.
In particular, a debugger or a notebook you open can give the agent your
editor session and root access.

[Setup](#switch-it-on-and-off) · [Clients and connection errors](mcp-clients.md) ·
[Tools, limits and transfers](mcp-tools.md) · [Forwarded ports](#forwarded-ports) ·
[Older kernels](#older-kernels)

## Switch it on and off

Use an [image with MCP](images.md#which-tag). The
[Docker quick start](../README.md#try-it-on-your-laptop) already has a
long random password and a suitable volume. From the same directory, run
these commands **once** to add a separate token.

```bash
export WORKSPACE_MCP_TOKEN="$(openssl rand -hex 32)"
printf 'MCP_TOKEN=%s\n' "$WORKSPACE_MCP_TOKEN" >> my-workspace-config/config.env
docker restart my-workspace
docker logs --since 1m -f my-workspace
```

For Compose or a server, set a [browser login and a distinct MCP token](settings.md#mcp-access)
in the mounted configuration or container environment. Generate them
separately with `openssl rand -hex 16` and `openssl rand -hex 32`.
Check the [macOS volume](#macos) if applicable, then
[apply the change](settings.md#where-to-set-values). The login matters
even behind a proxy. The agent can try passwords from inside the container.

Look for `MCP is on at /mcp` in the latest startup log. Press Ctrl+C
to stop following the log. If you see `MCP is off:`, read the reason on
that line. `MCP_TOKEN is unset or empty` is normal and only appears in the
log. If MCP can't start with a supplied token, `just start` also shows the
reason. A healthy editor alone doesn't prove MCP is on.

[Connect a client](mcp-clients.md) in the same shell. Ask it to use the
workspace's `run` tool for `id -un && pwd`. Expect `agent` and
`/workspace/agent`.

To switch off, remove `MCP_TOKEN` from the environment and `config.env`,
then apply the change. If the token may have leaked, replace it and update your client.
A restart ends jobs and invalidates transfer keys. It does not remove
files from persistent storage.

## What is not prevented

- **Network.** The agent reaches whatever the container reaches, including
  internal services. It can send out anything it can read. It does not need your
  logins to use a service that trusts the container's network.
- **Workload identity.** The agent can reach cloud metadata and services on
  `127.0.0.1` that the platform exposes to the container. A local service
  discovery agent may act as the workload for any caller on loopback,
  without a credential. Ask the platform operator to remove unused identities
  and require credentials the agent can't read. Keep MCP off if you can't
  trust the agent with the access that remains.
- **Programs you start on a port without a login**, such as a development server, a
  debugger, or a database. The agent can connect to them. **Through a debugger, for example
  `node --inspect`, it can run code as you and then become root.** Switch MCP off, or do not
  debug, while an agent that you do not trust is at work.
- **Files it wrote that you run later.** These include scripts, build files,
  Git hooks and editor tasks. Review them first. Git normally refuses to open
  the agent's repositories as you ("dubious ownership"). Their configuration
  can run commands. Keep
  that protection. Do not add them to `safe.directory`. Clone them to your own folder.
- **Notebooks it wrote that you open in the editor.** In a folder that you trust, their stored
  output runs scripts with your session, which can become root. The same goes for editor
  extensions that show HTML files with their scripts. When the editor asks, trust your
  projects one by one. Leave `/workspace` itself untrusted. JupyterLab does not run the stored output
  of a notebook unless you trust the notebook.
- **Reading along in JupyterLab.** Notebook kernels publish the code that you run and its output
  on ports inside the container, without a login. The agent can read both.
  It still needs a key to execute code through the kernel.
- **Delaying a login to the editor.** The login form limits wrong tries for everyone together,
  and the agent can use them up. Then it refuses the right password too, until a minute after
  the agent stops. A session that is open continues.
- **Port 8080 while Caddy is down.** The agent cannot send a stop signal to Caddy. Should Caddy crash, the agent
  can answer in its place, for example with a false login page, until the supervisor restarts Caddy. Its startup
  script tries to kill all the agent's programs if it finds the port taken.
- **A service that your own image adds behind Caddy on a TCP port.** While it is down, the agent
  can answer in its place. Use a [Unix socket](architecture.md#route).
- **Shared memory in `/dev/shm`.** Only file permissions protect what is there.
- **Emptying world-writable files built into the image.** With Landlock 3 or
  newer, the kernel refuses the call, but the overlay file system can already
  have discarded the contents. This particular risk doesn't apply to files in
  volumes or files written since the container was created.
  Do not build files with mode `0666` or `0777` into an image.
- **Names and settings that every user may see.** These include the command lines of your
  processes, file names in `/etc/workspace`, whether a path exists, and readable
  files in `/etc` and `/opt`.
- **Use of CPU, memory, and disk.** You share the container's limits. The server tries to
  make its processes more likely to be killed first if memory runs out.
  That does not guarantee your processes survive.
- **Stopping its own server.** It restarts by itself. If the agent freezes it
  instead, the container becomes unhealthy. Restart the container.

## Forwarded ports

The editor can show a program that listens on a port at
`/code/proxy/<port>/` or `/code/absproxy/<port>/`. That page shares
the editor's origin. If the agent serves it, a script on the page could
use your editor session and become root.
While MCP is on, Caddy applies three restrictions.

- **Pages there run no scripts and send no forms.** Caddy adds
  `Content-Security-Policy: sandbox` even for your own apps. The initial
  request still reaches the program, so simple
  [login callbacks](tools.md#logins-that-open-a-browser) can work.
- **Some response headers are removed.** This includes `Set-Cookie`,
  `Clear-Site-Data`, `Service-Worker-Allowed`, `Strict-Transport-Security`, `Alt-Svc`, `NEL`,
  `Report-To`, and `Reporting-Endpoints`. Caddy also strips `WWW-Authenticate`, which would ask for a
  password in the editor's name. An app whose login needs one of them does not work there.
- **Programs there receive no cookies and no `Authorization` header.** Your browser would send
  all its cookies for this address, such as a company sign-in cookie. A proxy in front of
  the workspace might add a login. Your own apps on these ports don't receive them either.

The path check also matches other paths under `/code/` that contain
`/proxy` or `/absproxy` in any letter case.

To lift all three restrictions, set `WORKSPACE_ALLOW_PORT_SCRIPTS=true` and
[apply the change](settings.md#where-to-set-values). Pages then
run scripts, send forms, and use cookies as without MCP. **A page that the agent serves, or
puts in the place of a stopped app, can then control the editor and become root if you open
it.** The log says when the setting is in effect.

## What it cannot reach

Linux Landlock restricts which files the server and its children can open.
A second set of restrictions applies to jobs. Without Landlock (Linux
5.13 or newer with it enabled), or if the startup checks fail, MCP stays
off. It requires no additional container capability.

| Protected by default | How |
| --- | --- |
| Your other projects, `/home/dev`, `/cache`, `/tmp`, configuration contents and private runtime files | Jobs can work in `/workspace/agent` and their own temporary directory. You control [additional folders](#open-more-folders-to-it). They can read tools and system files, including accessible parts of `/usr`, `/opt`, `/etc`, `/proc` and `/sys`. Device permissions still matter under `/dev` |
| Root privileges | `agent` has no sudo privileges. Its programs cannot gain privileges directly |
| Browser services | Their sockets exclude `agent`. Through Caddy it needs the login. The [exceptions above](#what-is-not-prevented) matter even with a strong password |
| Your process environment | Separate Linux user and a [clean starting environment](mcp-tools.md#the-agents-home) with selected settings passed through |
| MCP token | Startup gives the server a hash to check incoming tokens. Jobs don't inherit the credential |

The server also blocks `keyctl` on all kernels because of a
[Landlock bypass on unpatched systems](https://ubuntu.com/security/CVE-2024-42318).

## Open more folders to it

See [how to share a folder or a fast disk](mcp-tools.md#share-a-folder).
Check for credentials, history and files you might run later before granting access.

## Move files

[Upload or download a file](mcp-tools.md#move-files) with a one-time key.
Check the destination before running the command on your laptop.

## Older kernels

Before version 3 (Linux 6.2), Landlock does not stop a program from emptying a
file. The server then blocks `truncate`, `openat2` and attempts to open a file
with `O_TRUNC` without write access. Version 1
(Linux 5.13 to 5.18) refuses to move a file into another directory. The startup
log identifies these two older versions.

GNU `tar`, uv, cargo, Git, and many others need those calls. On these kernels, the
agent's programs therefore load a small library,
[`compat.c`](../mcp/compat/compat.c), that substitutes allowed calls.
For example, it can move a file by copying it. This helps the bundled package managers, but has limits.

| Landlock | Fails | Instead |
|----------|-------|---------|
| 1 and 2 (Linux 5.13 to 6.1) | 32-bit programs, `io_uring` | Use native 64-bit programs and conventional I/O |
| | Programs built with `-fsanitize=address` | Set `ASAN_OPTIONS=verify_asan_link_order=0` |
| | The calls above in programs that do not load the library, including statically linked ones, such as most written in Go, and those started with an empty environment | `tar`, `mv` |
| 1 (Linux 5.13 to 5.18) | Hard links between directories, such as `git clone --local`, with "Invalid cross-device link" | Copy files or use `git clone --no-local` |

On version 1, moving a large folder takes as long as copying it, and a program that
still writes to a file while it is moved loses what it writes.

Distributions may add a newer Landlock to an older kernel. Run
`/scripts/doctor.sh` in the editor terminal to see the Landlock version.
"Operation not permitted" from a hard link has another cause. Usually the file
belongs to another user. `git clone --no-local` avoids that too.

## macOS

Some mounts from macOS treat every user as the owner. When ownership
doesn't stick, MCP stays off. The [Docker example](../README.md#try-it-on-your-laptop)
already uses a volume for `/workspace`. For the main Compose launcher,
add this to `.env` before running `just start`.

```dotenv
COMPOSE_FILE=compose.yaml:compose.mcp.yaml
```

The volume hides any existing `./workspace/agent` files from the container.
You see the new files in the editor but not in Finder. `just reset` deletes
that volume. The [template](../templates/enterprise/docs/configuration.md#agents-over-mcp)
has its own volume instructions.

On such host mounts, the agent can still change the permissions of another
file in `/workspace` if it knows the path, even where it cannot read or
change its contents.

## Forbid it in a downstream image

Remove the server in your Dockerfile so no setting can start it.

```dockerfile
RUN rm /usr/local/libexec/workspace-mcp
```
