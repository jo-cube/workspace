# Workspace

Workspace provides container images for development in the browser. Each
container runs [code-server](https://github.com/coder/code-server), which is
VS Code served as a web page, together with a terminal, Git and a set of
command-line tools. The larger images add language toolchains, clients for
databases and Kubernetes, and JupyterLab. Everything is served over HTTP on a
single port, so the same image can run on a laptop, on a server or on a
container platform.

The repository also contains a template for building a company image on top of
these, and an optional server that lets a local AI client work inside the
container as a separate user.

## What it is for

The tools are part of the image, while projects, the home directory and caches
live in volumes. The environment can therefore be updated, recreated or
switched to another image without losing your work. It suits a few situations
in particular:

- **Working on a remote machine** from a browser, through one HTTP port and
  without SSH.
- **Keeping the same environment in several places,** with the same versions of
  languages and tools wherever the image runs.
- **Trying something out,** such as a small prototype in Go or Kotlin or a look
  into a database, without installing anything on the host.
- **Sharing a setup within a team.** The [enterprise template](templates/enterprise/README.md)
  adds certificates, proxy settings, package registries and internal tools to a
  published image.
- **Giving an agent its own place to work.** Through the
  [Model Context Protocol](https://modelcontextprotocol.io/) (MCP), a local
  client can run commands in the container with its own user and folder. This is
  off by default. [Agents over MCP](docs/mcp.md) explains what the separation
  covers and [what it does not prevent](docs/mcp.md#what-is-not-prevented).

A container is meant for one person. Workspace doesn't manage users or create
workspaces on demand. A platform such as Coder can do that around it, and there
is [an example](docs/coder.md) to start from.

## Images

There are three images, each building on the one before.

| Image | Contents |
| --- | --- |
| `code` | Ubuntu 26.04 with code-server, Git, Bash, zsh and common command-line tools |
| `platform` | `code` with Python, Java, Kotlin, Gradle, Go, Rust and Node.js, and clients for Kubernetes, PostgreSQL, Redis, Kafka and S3 |
| `full` | `platform` with JupyterLab, kernels for Python, Bash, Rust, Go and Kotlin, debuggers and security scanners |

They are published for Linux on AMD64 and ARM64 as
`ghcr.io/jo-cube/workspace:<image>-<tag>`. `platform-latest` follows the stable
releases, and a full version such as `platform-2.1.0` selects a single one. The
[tool list](docs/tools.md) names everything that is included, and
[Choose an image](docs/images.md) covers tags and how to verify where an image
was built.

## Getting started

The images run with plain Docker. This example generates a password, keeps it
in a mounted configuration file, and stores projects, the home directory and
caches in volumes. The file is best kept outside any repository.

```bash
mkdir -m 700 my-workspace-config &&
  printf 'PASSWORD=%s\n' "$(openssl rand -hex 16)" > my-workspace-config/config.env

docker run -d --name my-workspace -p 127.0.0.1:8080:8080 \
  -v "$PWD/my-workspace-config:/etc/workspace:ro" \
  -v my-projects:/workspace -v my-home:/home/dev -v my-cache:/cache \
  ghcr.io/jo-cube/workspace:code-latest
```

The dashboard at <http://127.0.0.1:8080> links to the editor, which asks for the
password in `my-workspace-config/config.env`. Projects belong in `/workspace`.
With `full-latest`, the dashboard also links to JupyterLab, and the password is
the same.

The example publishes the port on the local machine only. The container speaks
plain HTTP, so wider access needs an HTTPS proxy in front of it. The
[container requirements](docs/container-requirements.md) describe that setup.

To work on files that already live on the host, use a checkout of this
repository. Its launcher mounts a local folder and is described in
[Local development](docs/local-development.md).

## How it fits together

[Caddy](https://caddyserver.com) is the only service that listens on the
published port. It passes requests on to code-server, JupyterLab and the MCP
server, which are started and supervised by
[s6-overlay](https://github.com/just-containers/s6-overlay). One password
protects both the editor and JupyterLab. Without one, the port stays closed to
other machines unless you allow it explicitly.

Settings come from environment variables or from the mounted configuration
file. An image of your own can add tools, services, routes and shell settings
without changing the ones that are built in. The
[architecture guide](docs/architecture.md) describes these parts in more detail.

## Documentation

| Topic | Guide |
| --- | --- |
| Using a checkout and its launcher | [Local development](docs/local-development.md) |
| Environment variables, logins and ports | [Settings](docs/settings.md) |
| Included tools, notebooks and browser logins from the terminal | [Tools](docs/tools.md) |
| Running on a server or on Kubernetes | [Container requirements](docs/container-requirements.md) |
| Running on Coder | [Coder integration](docs/coder.md) |
| Letting an agent work in the container | [Agents over MCP](docs/mcp.md), [connecting a client](docs/mcp-clients.md), [tools and file transfers](docs/mcp-tools.md) |
| Building a company image | [Enterprise template](templates/enterprise/README.md) |
| Moving to a newer version | [Upgrading](docs/upgrading.md) |
| How the images and services work | [Architecture](docs/architecture.md) |

A few problems have their cause in a different place from where they show up:

| What you see | Where it is explained |
| --- | --- |
| The container is healthy, but the browser gets no answer | [Startup rule](docs/architecture.md#startup-rule) |
| The container stops right after it starts | [Startup requirements](docs/container-requirements.md#startup-requirements) |
| A changed password or setting has no effect | [Where to set values](docs/settings.md#where-to-set-values) |
| A login in the terminal opens no page, or ends at `localhost` | [Logins that open a browser](docs/tools.md#logins-that-open-a-browser) |
| A web app on a forwarded port loads without scripts or a login | [Forwarded ports](docs/mcp.md#forwarded-ports) |
| An agent can't connect, or a file transfer fails | [Connection errors](docs/mcp-clients.md#if-it-does-not-connect) |

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) explains how the repository is organized and
how to build and test a change. [Releasing](docs/releasing.md) covers how
versions are published. Please report security issues
[privately](SECURITY.md).

## Licence

This repository is licensed under [Apache-2.0](LICENSE). The images bundle
third-party tools that keep their own licences. For example,
[`mc`](https://github.com/pgsty/mc) in `platform` and `full` is AGPL-3.0.
