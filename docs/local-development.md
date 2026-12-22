# Use a checkout on your laptop

Use this launcher to edit files that also live on your laptop. For an
image alone, see [Try it on your laptop](../README.md#try-it-on-your-laptop).

You need Docker with Compose v2 that supports `up --wait`, and
[just](https://just.systems/man/en/settings.html) 1.54 or newer.
Run the commands from the repository root. Builds also need Buildx.

## Start a workspace

**Use a trusted single-user machine.** The launcher sets the top directory
`./workspace` to mode `0777` so the container user can write there. Other local users with access
to the parent directory can then add or remove entries. By default there is no login.
Other containers may be able to connect too. On a shared host, use a
[login](settings.md#browser-logins) and control volume permissions yourself.

```bash
just start
just health
```

Expect `workspace healthy`. Open <http://localhost:8080> and choose
**Code Server**. Files you save under `/workspace` appear under `./workspace`
on the laptop. Put projects there, or clone them in the editor's terminal.
For notebooks, run `just start full` and open <http://localhost:8080/lab>.

`just start` uses the selected local image as it is, downloading it if
missing. `just pull` refreshes the selection and can replace a local build
with the same name. `just up` [builds from source](../CONTRIBUTING.md#build)
and starts the result. Both start commands wait up to 120 seconds for
Docker health after the download or build.

To keep a choice across commands, put these lines in `.env` beside the
`justfile`. Then `just start` serves `platform` on port 9090.

```dotenv
FLAVOR=platform
WORKSPACE_PORT=9090
```

See [all launcher settings](settings.md#image-and-port) and
[how to update an image](upgrading.md).

## Authentication

For a fresh login, put the output of `openssl rand -hex 16` after
`PASSWORD=` in `runtime-config/config.env`. Protect that file. If the
container is running, run `docker compose restart workspace`. See
[how login settings combine](settings.md#browser-logins) and
[when the port is reachable](architecture.md#startup-rule).

## Run a command

Use `just shell` for an interactive zsh terminal or `just exec` to pass
arguments, input and exit status through without a terminal. Both run as
`dev` in `/workspace` with `HOME=/home/dev`.

```bash
just exec pwd
printf 'hello\n' | just exec cat
just exec sh -c 'pwd && id -un'
```

Expect `/workspace`, then `hello`, then `/workspace` and `dev`. Use
`sh -c` when shell operators belong inside the container.

## If startup fails

- `just status` shows the container state and Docker health.
- `just logs` follows the service logs. Press Ctrl+C to stop following.
  Look for a closed port, an unreadable config file or a reason MCP stayed off.
- `just health` runs the [Docker probes](architecture.md#services)
  inside the container, even if you changed the host port. A healthy
  container can still be [closed to the browser](architecture.md#startup-rule).
- `just doctor` checks tools, browser services and write permissions as
  `dev`. Missing optional languages in `code` can give warnings. It also shows
  what the platform refuses to [debuggers](tools.md#if-a-debugger-is-refused)
  and [agents](mcp.md#older-kernels).

## Keep your work

| Inside | Compose storage | What survives `just down` |
| --- | --- | --- |
| `/workspace` | `./workspace` on the host | Projects |
| `/home/dev` | `home` volume | Settings, history and user files |
| `/cache` | `cache` volume | Package caches |
| `/etc/workspace` | `./runtime-config`, read-only | App configuration |

Docker seeds a new home volume with the image dotfiles. An existing home
keeps your edits across image changes. Changes elsewhere in the container,
including tools added under `/opt`, can disappear on recreation.

The main and enterprise launchers limit the container to 4096 processes and threads.
If new processes fail to start under high load, check `pids_limit` in
`compose.yaml`.

Use `just down` to stop and remove the container while keeping the mounts.
**Back up first** if you plan to reset. `just reset` also deletes Compose
volumes, including any [agent volume](mcp.md#macos). `just reset-workspace`
additionally deletes everything in `./workspace`. Both ask first.
`just --yes reset` skips that confirmation in scripts.
