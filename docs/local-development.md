# Local development

A checkout of this repository includes a launcher that runs the workspace on
your own machine and mounts a local folder into it. It suits projects whose
files should also be available outside the container. To run an image without a
checkout, see [Getting started](../README.md#getting-started).

The launcher is a [justfile](../justfile) on top of Docker Compose. It needs
Docker with a Compose v2 that supports `up --wait`, and
[just](https://just.systems/man/en/settings.html) 1.54 or newer. Building images
also needs Buildx. All commands run from the root of the repository.

## Start a workspace

The launcher is meant for a machine that only you use. It sets the top
directory `./workspace` to mode `0777` so that the container's user can write
there, which also lets other local users add or remove entries if they can reach
the parent directory. By default there is no login, and other containers on the
machine may be able to connect as well. On a shared host, set a
[login](#authentication) and manage the permissions of the mounted folder
yourself.

```bash
just start
just health
```

`just health` prints `workspace healthy` once everything answers, and the
dashboard is at <http://localhost:8080>. Files under `/workspace` in the
container are those in `./workspace` on the host. For notebooks, `just start full`
runs the image with JupyterLab, at <http://localhost:8080/lab>.

There are three ways to get an image, and they differ in where it comes from:

- `just start` uses the local image as it is and downloads it only if it is
  missing.
- `just pull` downloads the current image for the selected tag. This can replace
  a local build with the same name.
- `just up` [builds from source](../CONTRIBUTING.md#build) and starts the
  result.

`just start` and `just up` wait up to 120 seconds for the container to become
healthy. The download or build before that is not counted.

An `.env` file beside the `justfile` keeps a selection across commands. With
these lines, `just start` serves `platform` on port 9090:

```dotenv
FLAVOR=platform
WORKSPACE_PORT=9090
```

[Image and port](settings.md#image-and-port) lists all launcher settings, and
[Upgrading](upgrading.md) describes how to move to a newer image.

## Authentication

A password goes into `runtime-config/config.env`, which the launcher mounts
read-only into the container:

```bash
(umask 077 && printf 'PASSWORD=%s\n' "$(openssl rand -hex 16)" >> runtime-config/config.env)
docker compose restart workspace
```

The restart is needed because the file is read once, when the container starts.
[Browser logins](settings.md#browser-logins) explains how the login settings
combine, and the [startup rule](architecture.md#startup-rule) says when the port
can be reached without one.

## Run a command

`just shell` opens an interactive zsh. `just exec` runs a single command
without a terminal and passes arguments, standard input and the exit status
through, so it also works in scripts. Both run as `dev` in `/workspace` with
`HOME=/home/dev`.

```bash
just exec pwd
printf 'hello\n' | just exec cat
just exec sh -c 'pwd && id -un'
```

The last form is for shell operators that belong inside the container.

## If startup fails

- `just status` shows the state of the container and its Docker health.
- `just logs` follows the log of all services. The log says why a port is
  closed, a configuration file can't be read or MCP stays off.
- `just health` runs the [Docker probes](architecture.md#services) inside the
  container, so it doesn't depend on the host port. A healthy container can
  therefore still be [closed to the browser](architecture.md#startup-rule).
- `just doctor` checks tools, browser services and write permissions as `dev`.
  In `code`, the languages that this image doesn't include appear as warnings.
  It also shows what the platform refuses to [debuggers](tools.md#if-a-debugger-is-refused)
  and to [agents](mcp.md#older-kernels).

The launcher limits the container to 4096 processes and threads. If new
processes fail to start under high load, the limit is `pids_limit` in
`compose.yaml`. The enterprise template has the same one.

## Keep your work

| Inside | Compose storage | Contents |
| --- | --- | --- |
| `/workspace` | `./workspace` on the host | Projects |
| `/home/dev` | `home` volume | Settings, history and user files |
| `/cache` | `cache` volume | Package caches |
| `/etc/workspace` | `./runtime-config`, read-only | App configuration |

All four survive `just down`, which stops and removes the container. Anything
written elsewhere is lost when the container is recreated, including tools added
under `/opt`. Docker fills a new home volume with the dotfiles of the image. An
existing one keeps your edits when the image changes.

Two commands delete data, and both ask first. `just reset` removes the Compose
volumes, including an [agent volume](mcp.md#macos) if there is one.
`just reset-workspace` also deletes everything in `./workspace`. In a script,
`just --yes reset` skips the question.
