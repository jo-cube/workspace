# Local development

## Prerequisites

- Docker with BuildKit/buildx and Compose v2 with `up --wait` support
- [just](https://just.systems) 1.54 or newer

## Start a workspace

```bash
just start           # code, download only if the selected image is missing
just start platform
just start full
```

`just start` uses the local image as it is. Use `just pull <flavor>` to refresh it,
or `just up <flavor>` to build from this checkout, including your changes, before
starting. Both start commands wait up to 120 seconds for Caddy and every enabled
browser service to be healthy. A failed download, build, or readiness check
returns a failure; for a container that is not ready, inspect
`just logs`, `just status`, or `just doctor` for details.

## Access and commands

| Method | Command / URL |
|--------|---------------|
| Dashboard | `http://localhost:8080` |
| Browser IDE | `http://localhost:8080/code/` |
| Jupyter | `http://localhost:8080/lab` (`full`) |
| Proxy liveness | `http://localhost:8080/health` |
| Container state and Docker health | `just status` |
| Interactive shell | `just shell` |
| Run a command | `just exec git status` |

Shells and commands run as `dev` in `/workspace` with `HOME=/home/dev`.
`just exec` preserves arguments and exit status, passes stdin through, and
works without a terminal:

```bash
just exec python -c 'print("hello from Python")'
printf 'hello\n' | just exec cat
just exec sh -c 'git status && git diff --stat'
```

Use an explicit shell such as `sh -c` when you need shell operators inside
the container. Use `just shell` for interactive programs that need a terminal.

## Image and environment selection

The launchers load `.env` beside their `justfile`. Exported shell variables take precedence, and an
explicit flavor argument overrides `FLAVOR`:

```dotenv
FLAVOR=full
TAG=latest
REGISTRY=ghcr.io/jo-cube
WORKSPACE_PORT=9090
WORKSPACE_BIND_ADDRESS=127.0.0.1
PASSWORD='change-me'
JUPYTER_TOKEN='change-me-too'
```

This selects `ghcr.io/jo-cube/workspace:full-latest`. To use a specific published
release, set its `TAG`, then run `just start`.
Builds, pulls, and startup share the same image selection. See [Images](images.md).

## Authentication

`just start` needs no login on your own machine. Set `PASSWORD` or
`HASHED_PASSWORD` for code-server, or `JUPYTER_TOKEN` for JupyterLab, and both
applications require one. Without a credential, the workspace is reachable only
where that is safe: the [startup rule](architecture.md#startup-rule) has the
details, including `WORKSPACE_BIND_ADDRESS` and `WORKSPACE_ALLOW_NO_AUTH`. A
credential does not encrypt traffic; add TLS when you publish the port beyond
loopback, and have the HTTPS proxy send `X-Forwarded-Proto` so login cookies
are marked `Secure`.

Credentials can also live in `runtime-config/config.env`:

```bash
PASSWORD='change-me'
JUPYTER_TOKEN='change-me-too'
```

This optional, trusted shell-format file is gitignored, excluded from the build
context, and mounted read-only at `/etc/workspace/config.env`. Quote values
so shell metacharacters stay literal. A deployment can mount it elsewhere
and set `WORKSPACE_CONFIG_FILE` to that container path. An explicitly selected
unreadable file stops the container. The file is read once per container start,
so restart the container after changing it. Its other variables reach the
browser applications too.

Non-empty environment values override the same credential in this file; empty
values leave file credentials in effect. code-server gives `HASHED_PASSWORD`
priority over `PASSWORD`, even when the password came from the environment and
the hash came from a file. Its native `config.yaml` hashes also take priority;
remove an existing hash when switching to a plaintext password. Jupyter uses
the non-empty environment token before the file token, and both before a token in
its own configuration files.

`MCP_TOKEN` lets a [local agent](mcp.md) work in the workspace. It is not a login for
the browser applications. `MCP_READ_PATHS` and `MCP_WRITE_PATHS`
[open more folders](mcp.md#open-more-folders-to-it) to that agent.
`WORKSPACE_ALLOW_PORT_SCRIPTS=true` gives up a protection: with it, pages on
[forwarded ports](mcp.md#forwarded-ports) may run scripts and set cookies while MCP is on.

## Persistent data

| Path | Storage | Purpose |
|------|---------|---------|
| `/workspace` | `./workspace` bind mount | Project files |
| `/home/dev` | `home` named volume | User configuration and history |
| `/cache` | `cache` named volume | Package caches |
| `/etc/workspace` | `./runtime-config` read-only bind mount | Optional app configuration |

Image dotfiles seed a new home volume once; image updates preserve user edits.
Image-owned runtimes live outside `/home/dev`, so they remain available when
switching flavors or reusing volumes.

Compose limits the workspace to 4096 processes and threads, so runaway code
cannot take down the Docker host. Raise `pids_limit` in `compose.yaml` if you
need more.

`just start` makes the workspace bind root writable for the fixed `dev` user.
This assumes a trusted single-user host; use a deployment-specific UID or
mount policy on a multi-user host.

```bash
just down              # stop, preserve all data
just reset             # remove home/cache volumes, preserve project files
just reset-workspace   # also delete ./workspace contents
```

Both reset commands ask first. In a script, confirm with `just --yes reset`.

## Health and validation

```bash
just health    # probe Caddy and every enabled browser service
just doctor    # also check tools and filesystem permissions
just logs      # follow service logs
```

`just health` runs inside the selected Compose container, so it works with
custom host ports and bind addresses. `/health` is only a Caddy liveness probe.

For repository changes, run:

```bash
python3 -m unittest discover -s tests -v  # recipe behavior and Compose/Bake agreement
./scripts/smoke-test.sh all              # build and exercise every image, lifecycle, and kernel
./scripts/smoke-test.sh --no-build all   # exercise existing <flavor>-smoke images without rebuilding them
bash scripts/test-lifecycle.sh IMAGE     # lifecycle checks only, using an existing local image
(cd mcp && go test ./...)                # MCP server, on Linux
```

The recipe tests require Python 3, Just, and the Docker CLI; they do not need
a running Docker daemon. Smoke tests use isolated containers and volumes.
The smoke suite runs the shared lifecycle check once, using `full` when selected
to include Jupyter. It gates permission initialization with empty, root-owned
home/cache volumes, verifies configuration survives reuse, exercises health and
crash recovery, and checks shutdown with Docker's default 10-second stop budget.
Health polling is shortened only in test containers. Both scripts clean up their
own labeled containers and volumes on exit, including HUP, INT, and TERM; they
retain images and build caches for reuse.

## Jupyter kernels

`full` includes Python, Bash, Rust via Evcxr, Go via GoNB, and Kotlin kernels.
JupyterLab opens at `/workspace`. GoNB uses the Go compiler, so wrap expressions
in a function or use its `%%` shortcut:

```go
%%
fmt.Println(2 + 2)
```
