# Upgrading

**Updating your checkout does not update your image.** With a moving tag such as
`code-latest`, `just start` keeps the image you downloaded before, so run
`just pull <flavor>`, then `just start <flavor>`. If you pinned `TAG`, set it to the
new version instead, then run `just start <flavor>`. Until then, this page describes
an image you may not be running.

## From v2.0.0 to v2.1.0

Your data and logins stay as they are, and most people have nothing to do. New is
[MCP](mcp.md), which lets an agent on your laptop work in the workspace. It is off until
you set `MCP_TOKEN`.

- **To use MCP with an older copy of our `compose.yaml` or enterprise template,** add
  `MCP_TOKEN`, `MCP_READ_PATHS`, `MCP_WRITE_PATHS`, and `WORKSPACE_ALLOW_PORT_SCRIPTS` to the
  `environment` list. Without that, only values in `config.env` reach the container. On macOS,
  also take over [the volume](mcp.md#macos).
- **MCP needs a longer login than you may have:** at least 20 characters in `PASSWORD` and
  `JUPYTER_TOKEN`. While it is on, pages on [forwarded ports](mcp.md#forwarded-ports) run no
  scripts.
- **code-server and JupyterLab no longer listen on ports 8081 and 8888.** A script, health check,
  or route of your own that uses them must go through Caddy: `http://127.0.0.1:8080/code/` and
  `/lab`. `PORT=8081` is gone from the editor's terminal.
- **`/lab` answers 404 in `code` and `platform`,** which have no JupyterLab, instead of 502.
- **A container that cannot work now stops and says why,** for example with `--user`,
  `--cap-drop ALL`, `--init`, or a read-only `/run`. With the first two, it used to keep
  running without ever answering. See [container requirements](container-requirements.md).
- **There is a new user and group `agent`, both with ID 1500,** and `dev` is a member of the
  group. If your own image creates a user or group with that name or ID, choose another.
  If files in your volumes belong to ID 1500, change their owner before you switch MCP on.
- **The path `/mcp` is taken while MCP is on,** also if your own image has a Caddy route there.
- **`xdg-open` exists and prints the address,** because the container has no browser. See
  [logins that open a browser](tools.md#logins-that-open-a-browser).

## From v1.5.1 to v2.0.0

Your `/workspace`, `/home/dev`, and `/cache` data stays as it is. Find the sections
that describe you; the rest does not concern you.

### You start the workspace without our current Compose file

This covers plain `docker run`, Kubernetes, Coder, and an older copy of our
`compose.yaml` or enterprise template.

- **Without a login, port 8080 is now closed.** The container runs, but the browser
  gets no answer, and the log says why. Do one of these:
  - Set `PASSWORD`.
  - On your own machine, take the new `compose.yaml`. It tells the container that the
    port is published on loopback only, and no login is needed.
  - Behind a proxy that already asks for a login, set `WORKSPACE_ALLOW_NO_AUTH=true`.

### You use `just start` or our Compose file

- **Without a login, the workspace answers only to `localhost`, `127.0.0.1`, and
  `[::1]`.** Another host name gets a 403 response, and
  `WORKSPACE_BIND_ADDRESS=0.0.0.0` closes the port. Set `PASSWORD` if you need either.
- **At most 4096 processes and threads.** Very parallel work may fail to start new
  ones; raise `pids_limit` in `compose.yaml`.
- **`just start` downloads a missing image instead of building it.** To run your own
  changes, use `just up`, or `just build` before `just start`. The enterprise template
  still builds.
- **`just push`, `just push-all`, `just clean`, and `just clean-build-cache` are gone.**
  Only the release workflow publishes our images. `docker builder prune` deletes the
  build cache, for every project on your machine. The enterprise template keeps
  `just push`.
- **`just reset` and `just reset-workspace` ask before they delete data.** In a script,
  use `just --yes reset`. This applies to the enterprise template's `just reset` too.

### You set a password or token

One credential now protects both code-server and JupyterLab:

| You set only | What changes |
|--------------|--------------|
| `PASSWORD` | JupyterLab asks for it too |
| `JUPYTER_TOKEN` | code-server asks for it too |
| `HASHED_PASSWORD` | JupyterLab asks for a token that is new at every start; read it with `sudo cat /run/workspace/jupyter-token` in the editor's terminal, or set `JUPYTER_TOKEN` for a fixed one (required where `sudo` is switched off) |

With both a password and `JUPYTER_TOKEN`, each application keeps its own.

- **`JUPYTER_TOKEN` is gone from editor terminals and notebooks, and `PASSWORD` from
  notebooks.** If a script there needs the token, pass it under another variable name.
- **`config.env` is read once, at container start.** Restart the container after a
  change. A `PATH` in that file is ignored, and an unreadable `WORKSPACE_CONFIG_FILE`
  stops the container.
- **Behind HTTPS, log out and in again** so your browser replaces the old login
  cookie with a `Secure` one. Your HTTPS proxy must send `X-Forwarded-Proto`.

### You use our Coder example

Take the [new example](coder.md). The old one let other containers on the same Docker
host open the workspace without a login. The new one
sets a password, shows it in Coder, and serves JupyterLab as well. It needs a wildcard
access URL. It keeps the names of the home and workspace volumes, so your data stays.

### You build your own image on top of ours

- **Move your services out of `/etc/s6-overlay/s6-rc.d/user`.** If that directory
  exists, none of our services start. Keep `s6-rc.d/<name>/`, and enable it with the
  empty file `/etc/s6-overlay/user-bundles.d/user/contents.d/<name>`.
- **Do not replace our files.** Your own `/etc/caddy/Caddyfile` would bypass the rules
  above and open the port without a login. Put routes in `/etc/caddy/conf.d/*.caddy`
  and health checks in `/etc/workspace-health.d/*.sh`. Keep our `ENTRYPOINT`, which is
  now `/scripts/entrypoint.sh` instead of `/init`.
- **Startup steps, services, and health checks get a fixed `PATH`** without the
  language tools. Use full paths, such as `/opt/uv-tools/bin/ipython`.
- **Caddy runs as the user `caddy`.** Files it serves must be readable by every user.
- **A link in `/home/dev` or `/cache` to a directory owned by root** no longer becomes
  writable for `dev`. Change the owner of the target in your image.

[Extending the image](architecture.md#extending-the-image) has a complete example.

### You copied the enterprise template

Everything above applies. Also take over these files:

- `compose.yaml`, or a workspace without a login stays closed.
- `rootfs/`, `.dockerignore`, and the end of the `Dockerfile`: the new place for your
  tools, services, routes, startup steps, and health checks.
- `docker-bake.hcl` and `justfile`: the default base image is now set only in the
  `Dockerfile`, where you can
  [pin it](../templates/enterprise/docs/configuration.md#pin-the-base-image).

### You pull or build images in other ways

- **Patch images (`*-patch-*`) are no longer published.** Use a release, or a
  pre-release tag such as `<flavor>-<version>-rc.1` when there is one.
- **The bake variables `CACHE_FROM`, `CACHE_REGISTRY`, and `CACHE_IMAGE` are gone,** and
  the registry build cache is no longer updated. Remove them from your scripts.

### You monitor the container

- **A workspace that fails to start is reported unhealthy after about three minutes,**
  because startup now has 120 seconds before failed checks count. A working one is
  still reported healthy at its first passed check.
- **Cross-site browser requests other than `GET` and `HEAD` get a 403 response.** A web
  page on another site can no longer post to the workspace.
