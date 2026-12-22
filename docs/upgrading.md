# Upgrading

A new image takes effect when the container is recreated from it. Updating a
checkout or restarting a container leaves the old image in place. The
[image version](images.md#which-tag) tells you where you start. Read the
section for your version and all sections above it, and back up your volumes
before you switch.

- **With the main launcher,** `just pull` followed by `just start` moves to the
  current image. Give both the same flavor, for example `just pull full` and
  `just start full`. Without the pull, a cached image can stay in use. If you
  pinned `TAG`, change it first.
- **With Docker or on a platform,** recreate the container from the new image
  with the same volumes and login settings. Files outside the mounts are lost,
  so copy them out first.
- **With an enterprise image,** [update the pinned base](../templates/enterprise/docs/configuration.md#pin-the-base-image)
  and rebuild.

## From v2.1.0 to v2.2.0

Most installations need no preparation. The following parts apply if they match
your setup.

### You use a proxy that needs a login

**A login in `HTTP_PROXY` or `http_proxy` should be changed after the upgrade.**
In v2.1.0, it could appear in the container log of `full` and reach programs on
forwarded ports. This version keeps it out of both.

### You have an image of your own

**Scripts in `/etc/profile.d` now run in more shells.** Until now, zsh and
interactive Bash without a login ignored the scripts that an overlay adds
there. Both read them now, and zsh is the default in the editor's terminal. A
script written for one shell can therefore behave differently:

- `exit` closes the terminal. Use `return` to leave a script early.
- Syntax that a shell doesn't accept skips the rest of that file. In zsh, this
  includes `[ "$a" == b ]` and a pattern such as `/etc/tool/*.conf` that matches
  no file. Later files still load.
- zsh doesn't split an unquoted `$list` into words, so a loop over it runs once.

Files that only export variables aren't affected. [Shell settings](architecture.md#shell-settings)
describes what works everywhere.

**A copy of the v2.1.0 enterprise template keeps working** with the new base.
Its own startup lines can then read `proxy.env` a second time, which does no
harm as long as the file contains plain assignments. To move to the new
mechanism, update the base first. Then take over the new `Dockerfile` of the
template, with your pin and your changes, and leave out the old lines that
append to the startup files of Bash and zsh. Home volumes need no change.

**Routes to a Unix socket need [`network_proxy none`](architecture.md#route)**
if the container sets `HTTP_PROXY`. Without it, your service receives the login
of the proxy.

### You use MCP

**Programs on forwarded ports no longer receive cookies or `Authorization`.**
While MCP is on, this also applies to your own applications under
`/code/proxy/<port>/`, so one that has a login there stops working. If you set
`CODE_SERVER_COOKIE_SUFFIX`, these ports lead back to the editor's login page.
`WORKSPACE_ALLOW_PORT_SCRIPTS=true` lifts this, together with the other
[restrictions on forwarded ports](mcp.md#forwarded-ports) and with the risk
described there.

**Agent jobs inherit the proxy variables of the container.** Values that contain
`@` are left out, because they may include a login. `NO_PROXY` should contain
`localhost,127.0.0.1`. Otherwise a request from the agent to a server it started
itself can go to the proxy. [The agent's home](mcp-tools.md#the-agents-home) has
the details.

**An older copy of our Compose file doesn't pass on `MCP_MAX_WAIT_SECONDS`.**
To set this new [limit](settings.md#mcp-access) outside `config.env`, add it to
the `environment` list.

### You have a Go cache from an older `platform` or `full`

In older images, root owned some directories of the Go cache, and an existing
`/cache` volume may still contain them. If `go get` reports `permission denied` under
`/cache/go/pkg/mod` or `/cache/go/pkg/sumdb`, stop the Go commands that use the
cache and rename `pkg`, as `dev` in the editor's terminal:

```sh
mv -nT /cache/go/pkg /cache/go/pkg.old
```

If `pkg.old` exists already, choose another name. Go creates `pkg` again and
downloads the modules it needs. The old data stays in `pkg.old`, and programs in
`/cache/go/bin` stay in place. A new cache volume isn't affected.

### You read Caddy's log

Caddy's error log shows `?[hidden]` in place of the part of an address after
`?`, because that part can contain a token. Rules that look for a query there no
longer match.

## From v2.0.0 to v2.1.0

This version adds the [MCP server](mcp.md), which is off by default. Existing
logins keep working. The changes matter if you maintain your own launcher or
image, use internal ports, or want to connect an agent.

- **MCP with an older copy of our `compose.yaml` or enterprise template.** Add
  `MCP_TOKEN`, `MCP_READ_PATHS`, `MCP_WRITE_PATHS` and `WORKSPACE_ALLOW_PORT_SCRIPTS`
  to the `environment` list. Without them, only values in `config.env` reach the
  container. On macOS, [the volume](mcp.md#macos) is needed as well.
- **Requirements of MCP.** Logins and the token have a
  [minimum length](settings.md#mcp-access). Before you switch it on, read about
  [forwarded ports](mcp.md#forwarded-ports) and about the
  [risks of debuggers and trusted notebooks](mcp.md#what-is-not-prevented).
- **Ports 8081 and 8888 are closed.** code-server and JupyterLab no longer
  listen on them. A script, health check or route of your own has to go through
  Caddy, at `http://127.0.0.1:8080/code/` and `/lab`. `PORT=8081` is gone from the
  editor's terminal.
- **`/lab` answers 404 in `code` and `platform`,** which have no JupyterLab,
  instead of 502.
- **An unsuitable environment stops the start, with a reason.** This concerns a
  non-root `--user`, `--cap-drop ALL`, `--init` and a read-only `/run`. With the
  first two, the container used to run without ever answering. See
  [container requirements](container-requirements.md#startup-requirements).
- **There is a new user and group `agent`, both with ID 1500,** and `dev` is a
  member of the group. If your own image creates a user or group with that name
  or ID, choose another. If files in your volumes belong to ID 1500, change their
  owner before you switch MCP on.
- **MCP uses `/mcp` and `/mcp/file` while it is on.** Routes of your own with
  these paths have to move.
- **`xdg-open` exists and prints the address,** because the container has no
  browser. See [logins that open a browser](tools.md#logins-that-open-a-browser).

## From v1.5.1 to v2.0.0

The mounts `/workspace`, `/home/dev` and `/cache` stay as they are. Of the
following parts, only those that match your setup apply.

### You start the workspace without our current Compose file

This covers plain `docker run`, Kubernetes, Coder, and an older copy of our
`compose.yaml` or enterprise template.

Without a login, port 8080 is now closed outside the container. The container
runs, but the browser gets no answer, and the log says why. There are three ways
to open it:

- Set `PASSWORD`.
- On your own machine, take over the new `compose.yaml`. It tells the container
  that the port is published on loopback only, and then no login is needed.
- Set `WORKSPACE_ALLOW_NO_AUTH=true`, but only behind an
  [isolated login proxy](architecture.md#startup-rule).

### You use `just start` or our Compose file

- **Without a login, the workspace answers only to `localhost`, `127.0.0.1` and
  `[::1]`.** Another host name gets a 403 response, and
  `WORKSPACE_BIND_ADDRESS=0.0.0.0` closes the port. Both work once `PASSWORD` is
  set.
- **The container is limited to 4096 processes and threads.** Very parallel work
  may fail to start new ones. The limit is `pids_limit` in `compose.yaml`.
- **`just start` downloads a missing image instead of building it.** To run your
  own changes, use `just up`, or `just build` before `just start`. The enterprise
  template still builds.
- **The recipes push, push-all, clean and clean-build-cache are gone.** The
  [release workflow](releasing.md) publishes the main images, and the enterprise
  template keeps its push recipe. If you clear Docker's builder cache by hand
  instead, note that this can affect every project on the machine.
- **`just reset` and `just reset-workspace` ask before they delete data.** In a
  script, use `just --yes reset`. This applies to `just reset` in the enterprise
  template too.

### You set a password or token

One credential now protects **both** applications. A password alone also works
for JupyterLab, and a Jupyter token alone also works for the editor. With only a
hash, JupyterLab gets a new token at every start.
[Browser logins](settings.md#browser-logins) explains where to read it, how to
keep separate logins, and what to set if `sudo` is disabled.

- **`JUPYTER_TOKEN` is gone from the editor's terminals and from notebooks, and
  `PASSWORD` from notebooks.** A script that needs the token there can receive it
  under another variable name.
- **`config.env` is read once, when the container starts.** A change needs a
  restart. A `PATH` in that file is ignored, and an unreadable
  `WORKSPACE_CONFIG_FILE` stops the container.
- **Behind HTTPS, log out and in again,** so that the browser replaces the old
  login cookie with a `Secure` one. This requires that your HTTPS proxy sends
  `X-Forwarded-Proto`.

### You use our Coder example

Take over the [new example](coder.md). With the old one, other containers on the
same Docker host could open the workspace without a login. The new one sets a
password, shows it in Coder and includes JupyterLab. It needs a wildcard access
URL. The names of the home and workspace volumes are the same, so your data
stays.

### You build your own image on top of ours

- **Services have to move out of `/etc/s6-overlay/s6-rc.d/user`.** If that
  directory exists, none of our services start. The definition stays in
  `s6-rc.d/<name>/`, and the empty file
  `/etc/s6-overlay/user-bundles.d/user/contents.d/<name>` enables it.
- **Our files have to stay in place.** An `/etc/caddy/Caddyfile` of your own
  would bypass the rules above and open the port without a login. Routes belong
  in `/etc/caddy/conf.d/*.caddy` and health checks in
  `/etc/workspace-health.d/*.sh`. Keep our `ENTRYPOINT`, which is now
  `/scripts/entrypoint.sh` instead of `/init`.
- **Startup steps, services and health checks get a fixed `PATH`** without the
  language tools. Use full paths there, such as `/opt/uv-tools/bin/ipython`.
- **Caddy runs as the user `caddy`,** which needs read access to the files it
  serves.
- **A link in `/home/dev` or `/cache` to a directory that root owns** no longer
  becomes writable for `dev`. Change the owner of the target in your image.

[Extending the image](architecture.md#extending-the-image) has a complete
example.

### You copied the enterprise template

Everything above applies. The following files, relative to
`templates/enterprise/`, have changes that you need as well:

- `compose.yaml`. Without it, a workspace that has no login stays closed.
- `rootfs/`, `.dockerignore` and the end of the `Dockerfile`, for your tools,
  services, routes, startup steps and health checks.
- `docker-bake.hcl` and `justfile`. The default base image is now set only in the
  `Dockerfile`, where you can
  [pin it](../templates/enterprise/docs/configuration.md#pin-the-base-image).

### You pull or build images in other ways

- **Patch images (`*-patch-*`) are no longer published.** Use a release, or a
  pre-release tag such as `<flavor>-<version>-rc.1` if there is one.
- **The Bake variables `CACHE_FROM`, `CACHE_REGISTRY` and `CACHE_IMAGE` are gone,**
  and the build cache in the registry is no longer updated. Remove the variables
  from your scripts.

### You monitor the container

- **A workspace that fails to start is reported unhealthy after about three
  minutes,** because failed checks now count only after 120 seconds. One that
  works is still reported healthy at the first check it passes.
- **Requests marked `Sec-Fetch-Site: cross-site` get a 403 response** unless the
  method is `GET` or `HEAD`.
