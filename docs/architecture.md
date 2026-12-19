# Architecture

## Design

- Heavy tools live in cached internal image layers.
- A shared runtime overlay adds Caddy, s6 services, dotfiles, and validation scripts.
- Caddy provides one browser-facing port with path routing.
- code-server and JupyterLab own authentication; the [startup rule](#startup-rule) decides who can reach them.
- `/home/dev` contains persistent user state; image-owned tools live under `/opt` or `/usr/local`.

## Image graph

```text
ubuntu:26.04
└── base-core
    └── code-core
        └── polyglot-core
            └── platform-core
                └── full-core

runtime overlay + code-core     → code
runtime overlay + platform-core → platform
runtime overlay + full-core     → full
```

Only `code`, `platform`, and `full` are supported runtime images. The `*-core`
targets exist solely for build reuse.

## Runtime filesystem

```text
/workspace       user projects (bind mount)
/workspace/agent files of the user agent, only with MCP
/home/dev        persistent user state (named volume)
/cache           package caches (named volume)
/opt             image-owned runtimes and tools
/etc/workspace   optional app config (read-only bind mount)
/srv             static dashboard
```

An existing `/home/dev` volume is intentionally not reseeded on image updates,
so runtimes must never be installed there.

## Services

s6-overlay supervises:

- Caddy on `:8080`, the only fixed port; notebook kernels open others on the loopback
- code-server, and JupyterLab in `full`
- the [MCP server](mcp.md), if `MCP_TOKEN` is set

The last three listen on Unix sockets below `/run` that only Caddy can use, so a program of
the user `agent` cannot get past Caddy, or answer in the place of a service that is down. On a
TCP port it could do both.

Each service depends on s6-overlay's `base` bundle, so legacy
`cont-init.d/00-fix-perms` completes before any service starts. Ours also wait
for the one-shot `access` service, which applies the [startup rule](#startup-rule).
Disabled optional services idle without exposing a port.
Docker health status probes Caddy, through it every service enabled for the selected
image, and the MCP server if it is on, so a failed one cannot leave the container healthy.

### Users

code-server and JupyterLab run as `dev`, Caddy as `caddy`, and the MCP server with
everything it starts as [`agent`](mcp.md). Root only starts and
checks them, and does not trust what `dev` controls:

- **Programs:** the image's `PATH` starts with tool directories that `dev` can
  write to. The entrypoint therefore gives everything that s6-overlay starts a
  fixed `PATH` of system directories, and returns the image's `PATH` to the
  browser applications and to the container's command. The health check sets the
  same fixed `PATH`.
- **Files:** root creates nothing under `/home/dev` and `/cache`, and does not
  follow links there when it corrects the owner of a new volume.

`dev` has passwordless `sudo`, so this is a boundary only where sudo is switched
off, for example with Docker's `no-new-privileges` option.

`agent` has UID 1500 in every image, because its files stay in `/workspace`. `dev`
is in the group `agent` to edit those files, never the other way round.

Starting as root and switching users needs a few permissions from the platform;
[container requirements](container-requirements.md) lists them.

## Routes

```text
/                 static service links
/health           static 200 response
/code, /code/*    code-server
/lab, /lab/*      JupyterLab, only if ENABLE_JUPYTER is true, as in full
/mcp, /mcp/file   MCP server and its file transfers, only if it is on
```

Downstream images can [add routes](#route).

While MCP is on, Caddy adds `Content-Security-Policy: sandbox` to everything under
`/code/proxy/` and `/code/absproxy/`, where code-server passes on what other programs answer, and
removes some response headers, unless `WORKSPACE_ALLOW_PORT_SCRIPTS` is `true`; see
[forwarded ports](mcp.md#forwarded-ports).

Caddy refuses cross-site browser requests (`Sec-Fetch-Site: cross-site`) with
any method other than `GET` and `HEAD`, on every route.

## Startup rule

Whoever reaches the editor or JupyterLab without a login has a shell. At every
container start, `scripts/decide-access.sh` therefore decides where port 8080
listens. The first matching row applies:

| Situation | Caddy listens on | Extra check |
|-----------|------------------|-------------|
| `PASSWORD`, `HASHED_PASSWORD`, or `JUPYTER_TOKEN` is set, in the environment or the config file | all interfaces | both applications require a login |
| `WORKSPACE_ALLOW_NO_AUTH=true` | all interfaces | none; only for use behind your own login proxy |
| `WORKSPACE_BIND_ADDRESS` is `127.0.0.1` or `[::1]` | all interfaces | only `localhost`, `127.0.0.1`, and `[::1]` are accepted as host name, on every route |
| Anything else | container loopback | none; the log and `just start` say why |

Compose passes `WORKSPACE_BIND_ADDRESS`, the address it publishes the port on,
into the container. Without Compose the container cannot know how its port is
published, so a plain `docker run` without a login is not reachable from
outside. Set the variable yourself only if it is true.

**One credential protects both applications.** If only `PASSWORD` or only
`JUPYTER_TOKEN` is set, the other application uses the same value. With
`HASHED_PASSWORD` and no `JUPYTER_TOKEN`, JupyterLab gets a new token at every
start, written to `/run/workspace/jupyter-token` (readable by root only); run
`sudo cat /run/workspace/jupyter-token` in the editor's terminal to read it, or
set `JUPYTER_TOKEN` where `sudo` is switched off. If both are set, each
application keeps its own. [Authentication](local-development.md#authentication)
covers the config file and the order of precedence.

`MCP_TOKEN` does not count as a login here; [MCP](mcp.md) has its own rules.

**The host name check is not a login.** It stops web pages in your browser, not
programs: a process that can connect to the port can send any host name. That
includes containers on the same Docker network and, where the container engine
forwards to the host's loopback (Colima does, at `192.168.5.2`), any container
on that engine. Set a credential if you run containers you do not trust.

## Extending the image

A downstream image built `FROM` one of ours adds services, startup steps,
routes, and health checks as new files; it never edits or replaces ours. Keep
them in a directory that mirrors `/etc`. This example uses all four hooks:

```text
Dockerfile
etc/
├── caddy/conf.d/hello.caddy
├── cont-init.d/50-hello
├── s6-overlay/
│   ├── s6-rc.d/hello/
│   │   ├── dependencies.d/base          (empty)
│   │   ├── run
│   │   └── type
│   └── user-bundles.d/user/contents.d/
│       └── hello                        (empty)
└── workspace-health.d/hello.sh
```

```dockerfile
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

COPY --chmod=0755 etc/ /etc/
RUN caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
```

`--chmod=0755` makes the scripts executable. It also keeps `/etc` readable:
without it, `COPY` gives existing directories the modes from the build host.

The [enterprise template](../templates/enterprise/) is such an image, with a
directory for these files. [`tests/fixtures/overlay/`](../tests/fixtures/overlay/)
holds the files of this example, and the smoke test runs them in the template.

### Service

`s6-rc.d/<name>/` defines the service, and the empty file
`user-bundles.d/user/contents.d/<name>` enables it. `type` contains `longrun`.
`run` must stay in the foreground; s6 restarts it when it exits. It starts as
root, so drop to `dev` unless the service needs root:

```sh
#!/bin/sh
export HOME=/home/dev
exec s6-setuidgid dev caddy respond --listen 127.0.0.1:9000 --body "$(cat /run/hello/message)"
```

Keep the empty `dependencies.d/base`: it makes the service wait for the startup
steps.

Services start with the [fixed `PATH`](#users), which has no language tools.
Name such a program in full, for example `/opt/uv-tools/bin/ipython`, or set
`PATH="$WORKSPACE_IMAGE_PATH"` after dropping to `dev`:
`exec s6-setuidgid dev env PATH="$WORKSPACE_IMAGE_PATH" ipython`.

> **Never create `/etc/s6-overlay/s6-rc.d/user`.** Older s6-overlay examples
> enable services there. If that directory exists, s6-overlay ignores
> `user-bundles.d` completely: Caddy, code-server, and JupyterLab do not start,
> and the only hint is a deprecation warning in the log. Images up to `v1.5.1`
> contain the directory, so these hooks need a later base image.

### Startup step

Executable files in `/etc/cont-init.d/` run as root with the
[fixed `PATH`](#users), one after another in name order, before any service
starts. Ours is `00-fix-perms`; name yours
`NN-<name>` with a higher number:

```sh
#!/bin/sh
set -eu
mkdir -p /run/hello
echo "hello from the overlay" > /run/hello/message
```

Steps run at every container start, so they must be safe to repeat.

- **A failing step stops the container.** The remaining steps still run, then
  the container exits with status 1 and no service starts. If the workspace can
  work without the result, handle the error in the step and exit 0.
- **A slow step makes startup look failed.** Nothing stops a slow step, but no
  service answers until it ends. `just start` gives up after 120 seconds, and
  Docker reports the container unhealthy after about three minutes. The
  container keeps running and becomes healthy at a later check, once the step
  has ended.

Give network access in a step a short timeout, or move the work into a service.

### Route

Files matching `/etc/caddy/conf.d/*.caddy` are included in the `:8080` site
after our routes and before the dashboard. Use `handle` blocks, not site
blocks:

```caddyfile
handle /hello {
	reverse_proxy 127.0.0.1:9000
}
```

- **A route has no login.** The [startup rule](#startup-rule) and the cross-site
  check cover your route too, but Caddy never asks for a credential: anyone who
  can reach port 8080 can use the route. The service behind it must check access
  itself, including the `Origin` of WebSocket connections. Its pages also share
  an origin with code-server and JupyterLab, so serve only content you trust.
- **Prefer a Unix socket to a TCP port** if [MCP](mcp.md) may be on. While a service on a port
  is down, a program of the agent can take the port and answer on the editor's address. Let the
  startup step create a directory that only the service and Caddy can enter, such as
  `mkdir -p -m 0710 /run/hello && chown dev:caddy /run/hello`, let the service listen on
  `/run/hello/socket` with mode `0666`, and use `reverse_proxy unix//run/hello/socket`.
- Caddy strips `X-Real-Ip`, `X-Scheme`, and `Forwarded` before every route. To
  tell a proxied service about HTTPS, add `header_up X-Forwarded-Proto {forwarded_proto}`
  to `reverse_proxy`; without it, Caddy sends `http`.
- Caddy runs as the user `caddy`. It must be able to read the route files and
  anything they serve; it cannot read `/home/dev`.
- The first match wins, in file-name order and then in order within the file.
  Put `/hello/admin/*` before `/hello/*`.
- Our routes come first, so a `handle` block cannot override them. Directives
  outside a `handle` apply to every request that nothing before them answered,
  including the dashboard.
- An error in any file stops Caddy, and with it all browser access. The
  `caddy validate` line above turns that into a failed build.

Without any route files, Caddy logs the harmless warning `No files matching
import glob pattern`.

### Health check

Docker's health check runs every `/etc/workspace-health.d/*.sh` file with `sh`,
as root with the [fixed `PATH`](#users), after our own probes. A non-zero exit makes the check fail:

```sh
curl --noproxy '*' -fsS --max-time 2 http://127.0.0.1:9000/ >/dev/null
```

Each file is stopped after 5 seconds and then counts as failed. All probes
together share Docker's 10-second limit, so keep them fast. The name of a
failed file is in `docker inspect` under `State.Health.Log`, and in the output
of `just health`.

## Build system

- `docker/*.Dockerfile` — readable internal layers and the final runtime overlay
- `docker-bake.hcl` — dependency graph for the three supported images
- `compose.yaml` — local launcher
- `justfile` — thin build and runtime commands, including pull and command execution

Bake, Compose, and published releases use `<flavor>-<tag>` image names.
The launchers load `.env`, honor shell overrides, and wait for Docker health
before reporting successful startup. `just health` runs the same probe as
Docker; `/health` checks only Caddy liveness.
