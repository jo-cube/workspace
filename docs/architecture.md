# Architecture

The [entrypoint](../scripts/entrypoint.sh) checks the container and then hands
process 1 to s6-overlay, which starts the services and restarts any that exit.
Caddy receives all requests on port 8080 and passes them on. This page describes
these parts and how an image of your own can extend them. For a deployment,
[container requirements](container-requirements.md) is the better start.

## Services

A start has three stages:

1. The startup steps run as root. [`00-fix-perms`](../config/cont-init.d/00-fix-perms)
   prepares selected directories on the home and cache volumes.
2. The service `access` applies the [startup rule](#startup-rule), once. It writes
   the environment of the browser applications to a file that only root can read,
   and checks whether [MCP](mcp.md) can start.
3. The [built-in services](../config/s6/) wait for the startup steps and for
   `access`. One that is disabled just sleeps.

The editor, JupyterLab and the MCP server listen on Unix sockets under `/run`.
The permissions of a socket or of its directory keep agent jobs from connecting
to it directly and from answering in place of a stopped service. Notebook
kernels still open local ports.

[Docker's health check](../scripts/healthcheck.sh) asks Caddy for `/health`, then
for `/code/healthz` and `/lab` if these applications are enabled. It asks the MCP
server directly on its socket if MCP is on, and finally runs the
[probes of a downstream image](#health-check). It doesn't test an external proxy,
a login or a tool call.

### Users

code-server and JupyterLab run as `dev`, Caddy as `caddy`, and the MCP server
with its jobs as [`agent`](mcp.md). Startup and health checks need root, which
takes two precautions:

- **Programs.** In the larger images, the `PATH` starts with tool directories
  that `dev` can write to, and root must not run programs from there. The
  entrypoint therefore gives everything that s6-overlay starts a fixed `PATH` of
  system directories. The browser applications and the container's command get the
  image's `PATH` back. The health check sets the same fixed `PATH`.
- **Files.** Root corrects the owner of selected real directories under
  `/home/dev` and `/cache` without following links. Missing user directories are
  created as `dev`.

`dev` has `sudo` without a password. The separation between `dev` and root is
therefore a boundary only where `sudo` is switched off, for example with Docker's
`no-new-privileges` option.

`agent` has the user ID 1500 in every image, so that its files can stay on a
volume. `dev` is a member of the group `agent` and can edit those files. `agent`
isn't a member of the group `dev`.

The permissions that root needs to start and to switch users are listed under
[container requirements](container-requirements.md#startup-requirements).

## Routes

| Path | Response |
| --- | --- |
| `/` | [Dashboard](../config/index.html) from `/srv` |
| `/health` | A fixed `200 OK` from Caddy alone |
| `/code`, `/code/*` | Redirect to `/code/`, then code-server, without the prefix |
| `/lab`, `/lab/*` | JupyterLab when enabled |
| `/mcp`, `/mcp/file` | Agent tools and transfers when enabled |

The [Caddyfile](../config/Caddyfile) checks the host name first. On every route,
a request with `Sec-Fetch-Site: cross-site` gets a 403 response unless its method
is GET or HEAD. While MCP is on, [forwarded ports](mcp.md#forwarded-ports) have
additional restrictions. A downstream image can [add routes](#route).

Caddy's error log shows `?[hidden]` in place of the part of an address after `?`,
in the request and in its `Referer`, because that part can contain a token.

## Startup rule

Whoever reaches the editor or JupyterLab without a login has a shell. At every
start, [`scripts/decide-access.sh`](../scripts/decide-access.sh) therefore decides
where port 8080 listens. The first row that matches counts.

| Situation | Caddy listens on | Extra check |
| --- | --- | --- |
| `PASSWORD`, `HASHED_PASSWORD` or `JUPYTER_TOKEN` is set, in the environment or in the configuration file | All interfaces | Both applications require a login |
| `WORKSPACE_ALLOW_NO_AUTH=true` | All interfaces | None. Only for use behind your own login proxy |
| `WORKSPACE_BIND_ADDRESS` is `127.0.0.1` or `[::1]` (also `::1` inside the container) | All interfaces | Only `localhost`, `127.0.0.1` and `[::1]` are accepted as host name, on every route |
| Anything else | The container's loopback interface | None. The log and `just start` say why |

Compose passes the address on which it publishes the port into the container, as
`WORKSPACE_BIND_ADDRESS`. Without Compose, the container can't know how its port
is published, so a plain `docker run` without a login can't be reached from
outside. Set the variable yourself only if it is true.

[Browser logins](settings.md#browser-logins) explains how the credentials combine.
The MCP token doesn't count as a browser login. The dashboard and `/health` never
ask for a password.

**A check of the host name can't authenticate anyone.** It helps against a web
page that points its own host name at the workspace. Any program that can reach
the port can send `Host: localhost`, though. That includes neighbors on a Docker
network, and possibly other containers on engines that forward to the loopback
interface of the host, such as Colima. If you don't trust all of them, set a
login.

Access without a login is acceptable only behind a proxy that has one, and only if
**every** path to the container goes through that proxy. The network between the
two has to be isolated as well.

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

Only `code`, `platform` and `full` are meant to be run. The `*-core` targets exist
so that builds can share them. [Bake](../docker-bake.hcl) applies the
[runtime overlay](../docker/runtime.Dockerfile) to each selected core.

## Runtime filesystem

Projects, the home directory and caches are [stored outside the image](local-development.md#keep-your-work).
Tools belong under `/opt` or `/usr/local`, where an old home volume can't hide
them. The home of the agent is [inside its own folder](mcp-tools.md#the-agents-home).

## Extending the image

An image built `FROM` one of ours can add shell settings, services, startup steps,
routes, health checks and MCP guides. Each of them is a new file in a directory
that is read at startup, so the inherited files can stay as they are.

The following example adds a small service with a startup step, a route and a
health check. Its directory `etc/` mirrors `/etc`. The service listens on a TCP
port to keep the example short, so it is meant for a workspace with MCP off. The
[route](#route) section shows the variant with a socket.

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

`--chmod=0755` makes the scripts executable and keeps `/etc` readable. Without it,
the copied directories take their permissions from the build host, and services
may not be able to read them.

The files themselves are in [`tests/fixtures/overlay/`](../tests/fixtures/overlay/),
and the smoke test runs them in the [enterprise template](../templates/enterprise/),
which is such an image with a directory for these files. When the example runs,
`/hello` answers `hello from the overlay`.

### MCP guides

An agent can read short guides that explain how to do something in this
particular image. They are files in `/usr/local/share/workspace/help/`. The MCP
server lists their names at startup, in its instructions and in the description
of `run`, and the agent reads one with `run` and `/usr/bin/cat`. The server itself
never reads the text.

In the enterprise template, a file such as
`rootfs/usr/local/share/workspace/help/local-check.md` is enough, followed by a
new build. The name has to be unique. It starts with a lowercase ASCII letter,
followed by up to 31 lowercase ASCII letters, digits or hyphens, and ends in
`.md`.

The built-in guides stay under 1,500 bytes, but yours can be longer. Only commands
that work as `agent` in that image are useful there. Anyone in the container can
read the guides, so they must not contain secrets.

The template sets the permissions. In a build of your own, the directory and the
files must belong to root, be readable by everyone and be writable only for root.
The directory must also be searchable by everyone, and the guides must be regular
files. At startup, the container log names each entry that was skipped, including
links, and gives the reason.

### Shell settings

Settings for all shells go into one readable file, such as
`/etc/profile.d/50-tools.sh`. The name consists of letters, digits and hyphens, and
the syntax has to work in sh, Bash and zsh. Variables that programs should inherit
have to be exported.

```sh
export EDITOR=vim
```

Bash and zsh read these files once in each login or interactive shell, before the
profile or rc file of the user, also with an existing home volume. A plain
`bash -c` or `zsh -c` only inherits the settings of its parent, and services don't
read the files at all. [Agent jobs](mcp-tools.md#the-agents-home) do, because they
run in a Bash login shell, so the files must not contain secrets. Other users,
including root, can run login shells too. For that reason, only root should be able
to change the files.

### Service

`s6-rc.d/<name>/` defines a service, and the empty file
`user-bundles.d/user/contents.d/<name>` enables it. `type` contains `longrun`. The
empty file `dependencies.d/base` makes the service wait for the startup steps.
`run` starts the program and has to stay in the foreground, because s6 restarts it
when it exits. It starts as root, so it should switch to `dev` unless the service
needs root.

```sh
#!/bin/sh
export HOME=/home/dev
exec s6-setuidgid dev caddy respond --listen 127.0.0.1:9000 --body "$(cat /run/hello/message)"
```

Services have the [fixed `PATH`](#users), without the directories of the language
tools. A program from there needs its full path, for example
`/opt/uv-tools/bin/ipython`. Another way is to set the image's `PATH` after the
switch to `dev`, with
`exec s6-setuidgid dev env PATH="$WORKSPACE_IMAGE_PATH" ipython`.

> **The directory `/etc/s6-overlay/s6-rc.d/user` must not exist.** Older examples
> for s6-overlay enable services there. If it exists, s6-overlay ignores
> `user-bundles.d` completely. Caddy, code-server and JupyterLab then don't start,
> and the only hint is a deprecation warning in the log. Images up to `v1.5.1`
> contain the directory, so these hooks need a later base image.

### Startup step

Executable files in `/etc/cont-init.d/` run as root with the [fixed `PATH`](#users),
one after another in the order of their names, before any service starts. Ours is
`00-fix-perms`. Yours can be called `NN-<name>` with a higher number.

```sh
#!/bin/sh
set -eu
mkdir -p /run/hello
echo "hello from the overlay" > /run/hello/message
```

The steps run at every start of the container, so they have to be safe to repeat.
This is also the place to [generate settings](settings.md#generate-settings-at-startup).
A separate service that waits only for `base` would be too late for that, because
it can start at the same time as [`access`](../config/s6/access/).

- **A step that fails stops the container.** The remaining steps still run. Then
  the container exits with status 1, and no service starts. If the workspace can
  work without the result, handle the error in the step and exit with 0.
- **A slow step makes the start look failed.** Nothing stops it, but no service
  answers until it ends. `just start` gives up after 120 seconds, and Docker reports
  the container unhealthy after about three minutes. The container keeps running
  and becomes healthy at a later check, once the step has ended.

Network access in a step should have a short timeout, or move into a service.

### Route

Files that match `/etc/caddy/conf.d/*.caddy` become part of the `:8080` site, after
our routes and before the dashboard. They contain `handle` blocks:

```caddyfile
handle /hello {
	reverse_proxy 127.0.0.1:9000
}
```

**Access.** A route has no login. The [startup rule](#startup-rule) and the
cross-site check apply to it as well, but Caddy never asks for a credential, so
anyone who can reach port 8080 can use the route. The service behind it has to
check access itself, including the `Origin` of WebSocket connections. Its pages
share an origin with code-server and JupyterLab, so it should serve only content
that you trust.

**Order.** The first match wins, by file name and then by position in the file, so
`/hello/admin/*` belongs before `/hello/*`. Our routes come first, and a `handle`
block can't override them. Directives outside a `handle` apply to every request
that nothing before them has answered, including those for the dashboard.

**Errors.** An invalid route can stop Caddy and with it all access from the
browser. The line with `caddy validate` above finds errors in the configuration
during the build. Without any route files, Caddy logs the warning
`No files matching import glob pattern`, which is harmless.

**Headers and files.** Caddy removes `X-Real-Ip`, `X-Scheme` and `Forwarded` before
every route. It tells a service `http` as the scheme unless `reverse_proxy` contains
`header_up X-Forwarded-Proto {forwarded_proto}`. Caddy runs as the user `caddy`,
which must be able to read the route files and everything they serve. By default,
it can't read `/home/dev`.

#### A service on a Unix socket

A socket is the better choice if [MCP](mcp.md) may be on. While a service on a TCP
port is down, a program of the agent can take the port and answer on the editor's
address. To prevent this, let the startup step create a directory that only the
service and Caddy can enter, for example with
`mkdir -p -m 0710 /run/hello && chown dev:caddy /run/hello`. The service then
listens on `/run/hello/socket` with mode `0666`, and the route leads there:

```caddyfile
handle /hello {
	reverse_proxy unix//run/hello/socket {
		transport http {
			network_proxy none
		}
	}
}
```

`network_proxy none` is needed because Caddy applies the container's `HTTP_PROXY`
to a socket too, even with `localhost` in `NO_PROXY`. Your service would then
receive a rewritten address and the login of the proxy.

#### A service on another host

A route can also lead to a service outside the container. For an `http://` address,
Caddy passes on the host name that the browser used. A server or a proxy that
selects the site by its name then doesn't find it. This header sends the name from
the route instead:

```caddyfile
handle /reports {
	reverse_proxy http://reports.internal.example.com {
		header_up Host {upstream_hostport}
	}
}
```

With an `https://` address, Caddy does this by itself. Leave `network_proxy none`
out of these routes if they need the proxy to reach the other host.

### Health check

Docker's health check runs every `/etc/workspace-health.d/*.sh` file with `sh`, as
root with the [fixed `PATH`](#users), after our own probes. A nonzero exit status
makes the check fail. This probe belongs to the example service:

```sh
curl --noproxy '*' -fsS --max-time 2 http://127.0.0.1:9000/ >/dev/null
```

Each file has a limit of 5 seconds, and a timeout counts as a failure. All probes
together share Docker's limit of 10 seconds, so they should be fast. The name of a
file that failed is in `docker inspect` under `State.Health.Log`, and in the output
of `just health`.
