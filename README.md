# Workspace

Containerized development workspace images and an enterprise overlay template.

## Repository structure

| Directory | Purpose |
|-----------|---------|
| [`docker/`](docker/) | Internal image layers and the shared runtime overlay. |
| [`config/`](config/) | Runtime Caddy, s6, shell, dotfile, and dashboard config. |
| [`mcp/`](mcp/) | MCP server for local agents. |
| [`scripts/`](scripts/) | Local/runtime validation helpers. |
| [`docs/`](docs/) | Operational documentation. |
| [`templates/enterprise/`](templates/enterprise/) | Enterprise CA, proxy, registry, Git, and internal-tool overlay. |

## Quick start

```bash
just start           # code
just start platform
just start full
```

`just start` downloads the published image when it is missing locally, and never
builds. Use `just up <flavor>` to build from this checkout and start the result.
Both wait for the proxy and enabled browser services to be healthy.

Images use `<flavor>-<tag>`, such as `platform-latest`. Set `FLAVOR`, `TAG`, and
`REGISTRY` in `.env` to use the same selection for builds, pulls, and startup;
shell environment values take precedence. For a specific release, set
`TAG=1.3.0`, then run `just start`. Use `just pull` to refresh a moving tag such
as `latest`.

Use `just shell` for an interactive terminal, or `just exec <command> ...` to
run a command as `dev` in `/workspace`, including pipelines:

```bash
just exec git status
printf 'hello\n' | just exec cat
just health          # proxy and enabled services
just status          # container state and Docker health
```

Open:

- `http://localhost:8080` — workspace links
- `http://localhost:8080/code/` — code-server
- `http://localhost:8080/lab` — JupyterLab in `full`
- `http://localhost:8080/health` — proxy liveness

## Supported images

| Image | Contents |
|-------|----------|
| `code` | Ubuntu 26.04, core CLI tools, Caddy, s6-overlay, and code-server |
| `platform` | `code` plus Python 3.15, Java 25, Kotlin, Gradle, Go, Rust, Node.js, and platform tools |
| `full` | `platform` plus JupyterLab, multi-language kernels, debugging, and security tools |

The `*-core` Bake targets are internal build layers, not supported runtime
images.

`full` includes JupyterLab kernels for Python, Bash, Rust via Evcxr, Go via
GoNB, and Kotlin.

`/workspace` is the bind-mounted project root. `/home/dev` preserves user
state such as history and configuration. Image-owned runtimes and tools live
outside `/home/dev`, so switching images or reusing the home volume does not
hide them.

## Optional auth

`just start` publishes the workspace on `127.0.0.1` and needs no login there. To
require one, set a password in `.env` or `runtime-config/config.env`; it
protects code-server and JupyterLab:

```bash
PASSWORD='change-me'
```

`HASHED_PASSWORD` takes a code-server password hash instead, and `JUPYTER_TOKEN`
sets a separate login for JupyterLab.

Without a login, the workspace is not reachable from other machines, even with
`WORKSPACE_BIND_ADDRESS=0.0.0.0`. The
[startup rule](docs/architecture.md#startup-rule) explains this, its limits, and
how to run without a login behind your own login proxy. A login does not encrypt
traffic; add TLS when you publish the port beyond loopback, and have the HTTPS
proxy send `X-Forwarded-Proto`.

`runtime-config/` is mounted read-only at `/etc/workspace` and excluded from
Git and the Docker build context.

## Enterprise overlay

```bash
cd templates/enterprise
just start
```

The enterprise module adds non-secret CA, proxy, Git, registry, and internal
tool configuration to `platform` by default. Keep secrets in
`templates/enterprise/secrets/`, environment variables, CI secrets, or a
platform secret store.

## Operational rules

- Prefer `just` and `docker buildx bake`.
- Keep managed service and shell config in the final runtime overlay.
- Keep credentials in the read-only `runtime-config/` mount.
- Treat `/home/dev` as persistent user state, not an image-owned tool location.
- Keep build logs gated and show only a short tail on failure.
- Add tests only when they freeze useful behavior or catch real regressions.
- Clean test containers and volumes; retain useful images and build cache.

## Requirements

- Docker with BuildKit/buildx
- Docker Compose v2 with `up --wait` support
- [`just`](https://just.systems) 1.54 or newer

## More docs

- [Upgrading from v1.5.1](docs/upgrading.md)
- [Images](docs/images.md)
- [Local development](docs/local-development.md)
- [Tool manifest](docs/tools.md)
- [Architecture](docs/architecture.md)
- [Agents over MCP](docs/mcp.md): let a local agent work in the workspace as its own user;
  [connect a client](docs/mcp-clients.md)
- [Container requirements](docs/container-requirements.md): user, capabilities, Kubernetes
- [Coder integration](docs/coder.md)
- [Releasing](docs/releasing.md)

## Licence

This repository is licensed under [Apache-2.0](LICENSE). The images bundle
third-party tools that keep their own licences; `mc` in `platform` and `full`,
for example, is AGPL-3.0.
