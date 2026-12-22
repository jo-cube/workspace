# Architecture

The [entrypoint](../scripts/entrypoint.sh) checks the container, then
hands process 1 to s6-overlay. This supervisor starts the services and
restarts them if they exit. Caddy routes requests to them on port 8080.
For a deployment, start with [container requirements](container-requirements.md).

## Services

1. Startup steps run as root. [`00-fix-perms`](../config/cont-init.d/00-fix-perms)
   prepares selected directories on the home and cache volumes.
2. The `access` service applies the [startup rule](#startup-rule) once.
   It prepares the browser environment in a root-only file and checks
   whether [MCP](mcp.md) can start.
3. The [built-in services](../config/s6/) wait for both the base startup
   steps and `access`. Disabled services sleep. The editor, JupyterLab and
   MCP use Unix sockets under `/run`. Socket permissions or the containing
   directory keep agent jobs from connecting directly or answering in
   place of a stopped service. Notebook kernels still open local ports.

[Docker health](../scripts/healthcheck.sh) checks Caddy at `/health`,
`/code/healthz` and `/lab` for enabled browser apps, then the MCP socket
directly if active, then [downstream probes](#health-check). It doesn't
test an external proxy, a login or a tool call.

### Users

code-server and JupyterLab run as `dev`, Caddy as `caddy`, and the MCP server with
its jobs as [`agent`](mcp.md). Startup and health checks need root.
The default services take these precautions.

- **Programs.** On the larger images, the image `PATH` starts with tool directories that `dev` can
  write to. The entrypoint therefore gives everything that s6-overlay starts a
  fixed `PATH` of system directories, and returns the image's `PATH` to the
  browser applications and to the container's command. The health check sets the
  same fixed `PATH`.
- **Files.** Root corrects ownership on selected real directories under
  `/home/dev` and `/cache` without following links. The startup script
  creates missing user directories as `dev`.

`dev` has passwordless `sudo`, so this is a boundary only where sudo is switched
off, for example with Docker's `no-new-privileges` option.

`agent` has UID 1500 in every image, so its files can stay on a volume. `dev`
is in the group `agent` to edit those files, and `agent` does not join the `dev` group.

See [container requirements](container-requirements.md) for the permissions needed
to start as root and switch users.

## Routes

| Path | Response |
| --- | --- |
| `/` | [Dashboard](../config/index.html) from `/srv` |
| `/health` | Static `200 OK` from Caddy alone |
| `/code`, `/code/*` | Redirect to `/code/`, then proxy to code-server without the prefix |
| `/lab`, `/lab/*` | JupyterLab when enabled |
| `/mcp`, `/mcp/file` | Agent tools and transfers when enabled |

The [Caddyfile](../config/Caddyfile) checks the host first. On every
route, requests with `Sec-Fetch-Site: cross-site` get 403 unless the method
is GET or HEAD. While MCP is active, [forwarded ports](mcp.md#forwarded-ports)
have additional restrictions. Downstream images can [add routes](#route).

## Startup rule

Whoever reaches the editor or JupyterLab without a login has a shell. At every
container start, [`scripts/decide-access.sh`](../scripts/decide-access.sh) decides where port 8080
listens. The first matching row wins.

| Situation | Caddy listens on | Extra check |
|-----------|------------------|-------------|
| `PASSWORD`, `HASHED_PASSWORD`, or `JUPYTER_TOKEN` is set, in the environment or the config file | all interfaces | both applications require a login |
| `WORKSPACE_ALLOW_NO_AUTH=true` | all interfaces | none, only behind your own login proxy |
| `WORKSPACE_BIND_ADDRESS` is `127.0.0.1` or `[::1]` (also `::1` inside the container) | all interfaces | only `localhost`, `127.0.0.1`, and `[::1]` are accepted as host name, on every route |
| Anything else | container loopback | none. The log and `just start` say why |

Compose passes `WORKSPACE_BIND_ADDRESS`, the address it publishes the port on,
into the container. Without Compose the container cannot know how its port is
published, so a plain `docker run` without a login is not reachable from
outside. Set the variable yourself only if it is true.

See [how credentials combine](settings.md#browser-logins). The MCP token
doesn't count as a browser login. The dashboard and `/health` don't require
a password even in login mode.

**A host name check cannot authenticate a user.** It helps stop a web page
using its own host name. Any program that can reach the port can send
`Host: localhost`. That includes neighbors on a Docker network and possibly
other containers on engines that forward to the host's loopback, including
Colima. Require a login if you don't trust all of them.

Only allow anonymous access behind a proxy when **every** path to the
container goes through that login. Isolate the backend network too.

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
targets exist solely for build reuse. [Bake](../docker-bake.hcl) applies
the [runtime overlay](../docker/runtime.Dockerfile) to each selected core.

## Runtime filesystem

[Compose storage](local-development.md#keep-your-work) keeps project,
home and cache data outside the image. Put runtime tools under `/opt` or
`/usr/local` so an old home volume can't hide them. The agent's home is
[inside its project folder](mcp-tools.md#the-agents-home).

## Extending the image

A downstream image built `FROM` one of ours adds shell settings, services,
startup steps, routes, health checks and MCP guides as new files. Leave
the inherited files in place. This local service example mirrors `/etc`.
Keep MCP off for this TCP example.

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
ARG BASE_IMAGE=ghcr.io/jo-cube/workspace:code-latest
FROM ${BASE_IMAGE}

COPY --chmod=0755 etc/ /etc/
RUN caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
```

`--chmod=0755` makes the scripts executable. It also keeps `/etc` readable.
Without it, permissions from the build host can make copied directories
unreadable to services.

The [enterprise template](../templates/enterprise/) is such an image, with a
directory for these files. [`tests/fixtures/overlay/`](../tests/fixtures/overlay/)
holds the `etc/` files. The smoke test runs them in the template.
With the image running locally, open `/hello`. You should see
`hello from the overlay`.

### MCP guides

The server lists guide names from `/usr/local/share/workspace/help/` at
startup in its instructions and the description of `run`. The agent can
read a guide with `run` and `/usr/bin/cat`. The server never reads the text.

To teach one local workflow, add a file such as
`rootfs/usr/local/share/workspace/help/local-check.md` to the enterprise
template and rebuild. No registration is needed. Use a unique name
starting with a lowercase ASCII letter, followed by up to 31 lowercase
ASCII letters, digits or hyphens, then `.md`.

The built-in guides stay under 1,500 bytes. Your guides can be longer.
Include only commands that work as `agent` in that image. Anyone in the
container can read the guides, so leave out secrets.

The template sets the permissions. For a custom build, use a
root-owned directory and regular files readable by everyone, with write
access only for root. The directory must also be searchable by everyone.
At startup the container log names each skipped entry, including links,
and explains why the server skipped it.

### Shell settings

Put shared settings in one readable file such as `/etc/profile.d/50-tools.sh`.
Use simple names with letters, digits and hyphens, and shell syntax that
works in sh, Bash and zsh. Export variables that programs should inherit.

```sh
export EDITOR=vim
```

Bash and zsh read these files once in login or interactive shells, before
the user's profile or rc file, even with an existing home volume. A plain
`bash -c` or `zsh -c` only inherits the settings of its parent. Services
don't source these files. [Agent jobs](mcp-tools.md#the-agents-home) run
in a Bash login shell, so keep secrets out. Other users including root
can also run login shells. Only root should be able to change the files.

### Service

`s6-rc.d/<name>/` defines the service, and the empty file
`user-bundles.d/user/contents.d/<name>` enables it. `type` contains `longrun`.
`run` must stay in the foreground. s6 restarts it when it exits. It starts as
root, so drop to `dev` unless the service needs root.

```sh
#!/bin/sh
export HOME=/home/dev
exec s6-setuidgid dev caddy respond --listen 127.0.0.1:9000 --body "$(cat /run/hello/message)"
```

Keep the empty `dependencies.d/base`. It makes the service wait for the startup
steps.

Services start with the [fixed `PATH`](#users), which omits the image's language tool directories.
Name such a program in full, for example `/opt/uv-tools/bin/ipython`, or set
`PATH="$WORKSPACE_IMAGE_PATH"` after dropping to `dev` with
`exec s6-setuidgid dev env PATH="$WORKSPACE_IMAGE_PATH" ipython`.

> **Never create `/etc/s6-overlay/s6-rc.d/user`.** Older s6-overlay examples
> enable services there. If that directory exists, s6-overlay ignores
> `user-bundles.d` completely. Caddy, code-server, and JupyterLab do not start,
> and the only hint is a deprecation warning in the log. Images up to `v1.5.1`
> contain the directory, so these hooks need a later base image.

### Startup step

Executable files in `/etc/cont-init.d/` run as root with the
[fixed `PATH`](#users), one after another in name order, before any service
starts. Ours is `00-fix-perms`. Name yours
`NN-<name>` with a higher number.

```sh
#!/bin/sh
set -eu
mkdir -p /run/hello
echo "hello from the overlay" > /run/hello/message
```

Steps run at every container start, so they must be safe to repeat.
To [generate settings at startup](settings.md#generate-settings-at-startup),
use a step here. A separate service that waits only for `base` can start
alongside [`access`](../config/s6/access/).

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
after our routes and before the dashboard. Put a `handle` block inside the site.

```caddyfile
handle /hello {
	reverse_proxy 127.0.0.1:9000
}
```

- **A route has no login.** The [startup rule](#startup-rule) and the cross-site
  check cover your route too, but Caddy never asks for a credential. Anyone who
  can reach port 8080 can use the route. The service behind it must check access
  itself, including the `Origin` of WebSocket connections. Its pages also share
  an origin with code-server and JupyterLab, so serve only content you trust.
- **Prefer a Unix socket to a TCP port** if [MCP](mcp.md) may be on. While a service on a port
  is down, a program of the agent can take the port and answer on the editor's address. Let the
  startup step create a directory that only the service and Caddy can enter, such as
  `mkdir -p -m 0710 /run/hello && chown dev:caddy /run/hello`. Let the service listen on
  `/run/hello/socket` with mode `0666`, then use the route at the end of this section.
- Caddy strips `X-Real-Ip`, `X-Scheme`, and `Forwarded` before every route. To
  tell a proxied service about HTTPS, add `header_up X-Forwarded-Proto {forwarded_proto}`
  to `reverse_proxy`. Without it, Caddy sends `http`.
- Caddy runs as the user `caddy`. It must be able to read the route files and
  anything they serve. By default it cannot read `/home/dev`.
- The first match wins, in file-name order and then in order within the file.
  Put `/hello/admin/*` before `/hello/*`.
- Our routes come first, so a `handle` block cannot override them. Directives
  outside a `handle` apply to every request that nothing before them answered,
  including the dashboard.
- An invalid route can stop Caddy and all browser access. The
  `caddy validate` line above catches configuration errors during the build.

Without any route files, Caddy logs the harmless warning `No files matching
import glob pattern`.

For a service on a Unix socket, use this route:

```caddyfile
handle /hello {
	reverse_proxy unix//run/hello/socket {
		transport http {
			network_proxy none
		}
	}
}
```

Without `network_proxy none`, Caddy applies the container's `HTTP_PROXY` to the socket too, even with
`localhost` in `NO_PROXY`, and your service gets a rewritten address and the proxy's login. Leave the
setting out of routes to other hosts that need the proxy.

### Health check

Docker's health check runs every `/etc/workspace-health.d/*.sh` file with `sh`,
as root with the [fixed `PATH`](#users), after our own probes. A non-zero exit makes the check fail. For example, probe the service with

```sh
curl --noproxy '*' -fsS --max-time 2 http://127.0.0.1:9000/ >/dev/null
```

Each file runs under `timeout 5`. A timeout counts as a failure. All probes
together share Docker's 10-second limit, so keep them fast. The name of a
failed file is in `docker inspect` under `State.Health.Log`, and in the output
of `just health`.
