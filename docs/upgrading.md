# Upgrading

Updating your checkout leaves the running image unchanged. Check the
[image version](images.md#which-tag) and back up your volumes. From
[v1.5.1](#from-v151-to-v200), read both sections. From
[v2.0.0](#from-v200-to-v210), read just the first.

- **Main launcher.** If you pinned `TAG`, change it first. Run `just pull`
  then `just start` with the same flavor, for example `just pull full`
  followed by `just start full`. Otherwise a cached image can stay in use.
- **Docker or a platform.** Recreate the container from the new image
  with the same volumes and login settings. A restart alone uses the old
  image. Copy out any files outside the mounts first.
- **Enterprise image.** [Update the base pin](../templates/enterprise/docs/configuration.md#pin-the-base-image)
  and rebuild your overlay.

**Copied the v2.1.0 enterprise template?** You can keep it when you update
the base. The old startup lines can read `proxy.env` a second time, so use
plain assignments there. To switch to the new [shell hook](architecture.md#shell-settings),
update the base first, then take the new template Dockerfile, keeping your
pin and local changes. The old lines appending to Bash and zsh startup
files can go. No home volume changes are needed.

**Added a route to a Unix socket?** If your container sets `HTTP_PROXY`, add
[`network_proxy none`](architecture.md#route) to that route. Without it, your
service receives the proxy's login.

**Go downloads on `platform` and `full`.** A fresh cache needs no action.
An existing `/cache` volume hides the image's directories and may still
contain files owned by root. If `go get` reports `permission denied` under
`/cache/go/pkg/mod` or `/cache/go/pkg/sumdb`, stop Go commands using that
cache. In the editor terminal as `dev`, rename just `pkg`. Choose another
backup name if `pkg.old` already exists.

```sh
mv -nT /cache/go/pkg /cache/go/pkg.old
```

Retry the Go command. Go recreates `pkg` and downloads the modules it needs.
The old data stays in `pkg.old` and programs in `/cache/go/bin` stay in place.

## From v2.0.0 to v2.1.0

The new [MCP server](mcp.md) is off by default. Existing logins continue
to work. Review these changes if you maintain your own launcher, use
internal ports or want to connect an agent.

- **To use MCP with an older copy of our `compose.yaml` or enterprise template,** add
  `MCP_TOKEN`, `MCP_READ_PATHS`, `MCP_WRITE_PATHS`, and `WORKSPACE_ALLOW_PORT_SCRIPTS` to the
  `environment` list. Without that, only values in `config.env` reach the container. On macOS,
  also take over [the volume](mcp.md#macos).
- **Check the [login length and token requirements](settings.md#mcp-access)**
  before enabling MCP. Review [forwarded ports](mcp.md#forwarded-ports)
  and the [risks of debuggers and trusted notebooks](mcp.md#what-is-not-prevented).
- **code-server and JupyterLab no longer listen on ports 8081 and 8888.** A script, health check,
  or route of your own that uses them must go through Caddy at `http://127.0.0.1:8080/code/` and
  `/lab`. `PORT=8081` is gone from the editor's terminal.
- **`/lab` answers 404 in `code` and `platform`,** which have no JupyterLab, instead of 502.
- **A normal service start now stops and says why** with a non-root `--user`,
  `--cap-drop ALL`, `--init`, or a read-only `/run`. With the first two, it used to keep
  running without ever answering. See [container requirements](container-requirements.md).
- **There is a new user and group `agent`, both with ID 1500,** and `dev` is a member of the
  group. If your own image creates a user or group with that name or ID, choose another.
  If files in your volumes belong to ID 1500, change their owner before you switch MCP on.
- **MCP claims `/mcp` and `/mcp/file` when enabled.** Move any conflicting routes to other paths.
- **`xdg-open` exists and prints the address,** because the container has no browser. See
  [logins that open a browser](tools.md#logins-that-open-a-browser).

## From v1.5.1 to v2.0.0

Keep your `/workspace`, `/home/dev` and `/cache` mounts. Check the sections
that apply to your setup.

### You start the workspace without our current Compose file

This covers plain `docker run`, Kubernetes, Coder, and an older copy of our
`compose.yaml` or enterprise template.

- **By default, without a login, port 8080 is now closed outside the container.** The container runs, but the browser
  gets no answer, and the log says why. Choose one of the following.
  - Set `PASSWORD`.
  - On your own machine, take the new `compose.yaml`. It tells the container that the
    port is published on loopback only, and no login is needed.
  - Only behind an [isolated login proxy](architecture.md#startup-rule), set `WORKSPACE_ALLOW_NO_AUTH=true`.

### You use `just start` or our Compose file

- **Without a login, the workspace answers only to `localhost`, `127.0.0.1`, and
  `[::1]`.** Another host name gets a 403 response, and
  `WORKSPACE_BIND_ADDRESS=0.0.0.0` closes the port. Set `PASSWORD` if you need either.
- **At most 4096 processes and threads.** Very parallel work may fail to start new
  ones. Raise `pids_limit` in `compose.yaml`.
- **`just start` downloads a missing image instead of building it.** To run your own
  changes, use `just up`, or `just build` before `just start`. The enterprise template
  still builds.
- **The old push, push-all, clean and clean-build-cache recipes are gone.**
  The [release workflow](releasing.md) publishes the main images. Beware
  that clearing Docker's builder cache can affect every project. The
  enterprise template keeps its push recipe.
- **`just reset` and `just reset-workspace` ask before they delete data.** In a script,
  use `just --yes reset`. This applies to the enterprise template's `just reset` too.

### You set a password or token

One credential now protects **both** applications. A password alone
also works for JupyterLab and a Jupyter token alone also works for the
editor. With a hash alone you now need a fresh Jupyter token at every
start. [How logins combine](settings.md#browser-logins) explains where
to read it, how to keep separate logins and what to set without sudo.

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
- **Caddy runs as the user `caddy`.** Grant that user read access to files it serves.
- **A link in `/home/dev` or `/cache` to a directory owned by root** no longer becomes
  writable for `dev`. Change the owner of the target in your image.

[Extending the image](architecture.md#extending-the-image) has a complete example.

### You copied the enterprise template

Everything above applies. Also copy changes from the following paths,
relative to `templates/enterprise/`.

- `compose.yaml`, or a workspace without a login stays closed.
- `rootfs/`, `.dockerignore`, and the end of the `Dockerfile` for your
  tools, services, routes, startup steps, and health checks.
- `docker-bake.hcl` and `justfile`. The default base image is now set only in the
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
- **Requests marked `Sec-Fetch-Site: cross-site` get a 403 response**
  unless the method is `GET` or `HEAD`.
