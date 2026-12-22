# Workspace settings

This page lists every setting, where it can be set and when a change takes
effect. Most installations need only a [login](#browser-logins). For a server,
the [startup rule](architecture.md#startup-rule) and the
[HTTPS proxy](container-requirements.md#one-http-port) matter as well.

## Where to set values

| Where | What reads it | How to apply a change |
| --- | --- | --- |
| `.env` beside the `justfile`, or exported shell variables | `just` and Compose. Exported values win. Only selected variables reach the container | Run `just start` with the same flavor again |
| Container environment | The entrypoint and the services. Credentials can come from your platform's secret store | Recreate the container with the new values |
| `/etc/workspace/config.env` inside the container | The startup script, once per start | Restart the container. With Compose, `docker compose restart workspace` |

In the [Docker example](../README.md#getting-started), the file is
`my-workspace-config/config.env`, and `docker restart my-workspace` applies a
change. Both Compose launchers mount `runtime-config/` read-only at
`/etc/workspace`, and keep its contents and `.env` out of Git and the build
context. `just start` alone may leave a container running that hasn't changed
otherwise, and then an edited file has no effect until the restart.

**`config.env` is a script that root runs.** Startup sources it, so whoever can
write to it controls the container. Only trusted people should be able to. It
holds one shell assignment per line. Single quotes protect a literal value, such as a
hash that contains `$`, as long as the value has no single quote itself. The
path of a file mounted elsewhere has to be absolute.

Credentials don't belong in the image, in Git, on a command line or in a log.
Variables in the container environment are visible to everyone with access to
Docker.

### Generate settings at startup

The configuration file can also be written at each start, for example from a
secret store. For that, set `WORKSPACE_CONFIG_FILE=/run/login/config.env` in
the **container environment** and let an executable
[overlay step](architecture.md#startup-step), such as
`/etc/cont-init.d/50-login`, write the file. The service
[`access`](../config/s6/access/) waits until all `cont-init.d` steps have
finished. It then runs [`decide-access.sh`](../scripts/decide-access.sh), which
reads the file once. The built-in services wait for `access`.

The generator, the file and the data it comes from need the same protection as
`config.env`. A file that only root can read is still unsafe if the workload or
an MCP agent can write to the source. An agent could plant a `HASHED_PASSWORD`
there and take over the editor at the next start.

- **Fetching.** Use a short timeout, check that the required values are there,
  and accept only the names you expect. Quote each value with a shell quoting
  function. Keep shell tracing off, and keep the credentials for the store out
  of the [environment of the browser applications](#services).
- **Writing.** Create a new file with mode `0600` in a directory with mode
  `0700` that root owns, and rename it into place within that directory.
- **Failing.** Exit with a nonzero status on any error, so that startup stops,
  and never fall back to an old file. Startup itself notices only a file that it
  can't read. An empty one passes.

## Image and port

These settings belong to the launchers. Both pass the bind address into the
container, where the startup rule uses it. In `config.env` it has no effect,
neither on the published port nor on that decision.

| Name | Default | Effect |
| --- | --- | --- |
| `FLAVOR` | `code` | Main launcher only. An argument such as `just start full` wins |
| `REGISTRY` | `ghcr.io/jo-cube` | The main launcher appends `/workspace`. The [template](../templates/enterprise/docs/configuration.md#image-selection) takes a complete image repository instead |
| `TAG` | `latest` | The main launcher builds, pulls and starts `<flavor>-<tag>`. The template uses the tag directly |
| `WORKSPACE_PORT` | `8080` | Host port that leads to port 8080 of the container |
| `WORKSPACE_BIND_ADDRESS` | `127.0.0.1` with Compose, unset with plain Docker | Host interface for Compose. Inside the container, it tells startup how the port was published |
| `COMPOSE_FILE` | Compose finds `compose.yaml` here | Selects the Compose files, including the [optional agent volume](mcp.md#macos) |

## Browser logins

Both launchers forward the settings in this table and in the
[MCP table](#mcp-access). For each name, a **non-empty** value in the container
environment wins over the one in `config.env`. An empty value leaves the file in
charge. `WORKSPACE_CONFIG_FILE` itself can only come from Compose or the
container environment.

| Name | Default | Effect |
| --- | --- | --- |
| `WORKSPACE_CONFIG_FILE` | `/etc/workspace/config.env` | The file may be missing at the default path. If you name a path and it can't be read, startup stops |
| `PASSWORD` | Unset | Password for code-server. JupyterLab uses it too if neither a hash nor a separate token is set |
| `HASHED_PASSWORD` | Unset | Password hash for code-server. It wins over a plaintext password, wherever the two are set |
| `JUPYTER_TOKEN` | Unset | Separate login for JupyterLab. It is also the editor's password if neither password setting is used |
| `WORKSPACE_ALLOW_NO_AUTH` | Off | With `true` and no credential set, anyone who can reach the port uses the applications without a login. Meant only for a deployment behind an [isolated login proxy](architecture.md#startup-rule) |

One credential is enough to put **both** applications behind a login. A hash
can't serve as a token, so with a hash and no `JUPYTER_TOKEN`, startup
generates a new token each time. In `full`, `sudo cat /run/workspace/jupyter-token`
shows it in the editor's terminal. Without `sudo`, set `JUPYTER_TOKEN` yourself.

If the editor is enabled and both password settings have a value, the startup
log says where each comes from and which one wins. Startup doesn't look into
code-server's own `config.yaml`, where a hash can also override a plaintext
password. If a new password has no effect, an old hash in one of these places is
a likely reason.

JupyterLab receives its token as an argument inside the process, which
overrides a token in Jupyter's own configuration.

## MCP access

| Name | Default | Effect |
| --- | --- | --- |
| `MCP_TOKEN` | Unset, MCP off | Requests [MCP at startup](mcp.md#switch-it-on-and-off). A separate random bearer token of at least 32 characters, made of ASCII letters, digits and `. _ ~ + / = -` |
| `MCP_MAX_WAIT_SECONDS` | `50` | Longest [wait per call](mcp-tools.md#commands-and-jobs), a whole number from 1 to 50. Any other value gives a warning at startup and counts as 50 |
| `MCP_READ_PATHS` | Empty | Extra [folders](mcp.md#open-more-folders-to-it) that the agent may read, separated by colons |
| `MCP_WRITE_PATHS` | Empty | Extra folders that it may read and write, separated by colons |
| `WORKSPACE_ALLOW_PORT_SCRIPTS` | Off | `true` removes the [restrictions on forwarded ports](mcp.md#forwarded-ports) while MCP is on, for scripts and forms as well as for cookies and `Authorization`. A page there can then take over your session |

MCP needs a browser login, even behind a login proxy, because the agent could
otherwise use the editor from inside the container. The plaintext login of each
enabled application must have at least **20 characters**. A hash is accepted as
it is, since startup can't tell how long the password behind it is, so choose a
long random one. The token must differ from the password and from the Jupyter
token, and it never opens the editor.

Each workspace should have credentials of its own. Before you share access,
read [what is not prevented](mcp.md#what-is-not-prevented).

## Services

These flags are read only from the **container environment**. For Compose, add
them under `services.workspace.environment`, since the launchers don't pass
them on from `.env`. An `ENABLE_` flag is on only with the exact value `true`.

| Name | Image default | Effect |
| --- | --- | --- |
| `ENABLE_CODE` | `true` | Runs and probes code-server. When it is off, the dashboard still shows the link, and `/code/` can answer 502 |
| `ENABLE_JUPYTER` | `true` in `full`, `false` elsewhere | Runs, routes and probes JupyterLab. The flag can't add JupyterLab to an image that doesn't include it |
| `CS_DISABLE_PROXY` | Unset | `1` [disables code-server's port forwarding](https://coder.com/docs/code-server/FAQ), including [login callbacks](tools.md#logins-that-open-a-browser) that use it |

`ENABLE_CODE` and `ENABLE_JUPYTER` in `config.env` are ignored.

Other assignments in `config.env` reach the browser applications. They don't
configure Caddy, Docker's health checks or `just exec`, and startup restores the
`PATH` of the image. Assume that code you run can see these variables, with the
following exceptions:

- The editor doesn't receive `JUPYTER_TOKEN`.
- JupyterLab doesn't receive the password variables, and removes its token
  before it starts a notebook.
- Neither of them receives `MCP_TOKEN`.

JupyterLab hides the credentials of a proxy in the startup message of its
extension manager, but notebooks still inherit the proxy variables. The
[commands of an agent](mcp-tools.md#the-agents-home) start with an environment
of their own.

## Shell defaults

The [shell profile](../config/profile.d/workspace.sh) fills in values that are
missing or empty and adds the tool directories that exist to `PATH`. A changed
path tells a tool where to look. It doesn't install or move anything.

| Names | Defaults, in order | Used for |
| --- | --- | --- |
| `EDITOR`, `VISUAL`, `PAGER` | `nvim`, `nvim`, `less` | Editing and paging |
| `STARSHIP_CONFIG` | `/etc/starship.toml` | Prompt |
| `UV_CACHE_DIR`, `UV_TOOL_DIR`, `UV_TOOL_BIN_DIR` | `/cache/uv`, `/opt/uv-tools`, `/opt/uv-tools/bin` | uv downloads, tools and launchers |
| `GOPATH`, `GRADLE_USER_HOME` | `/cache/go`, `/cache/gradle` | Go and Gradle data |
| `SDKMAN_DIR`, `FNM_DIR` | `/opt/sdkman`, `/opt/fnm` | JVM and Node.js tool managers |
| `RUSTUP_HOME`, `CARGO_HOME` | `/opt/rust/rustup`, `/opt/rust/cargo` | Rust toolchains and packages |
| `LANG`, `LC_ALL`, `TZ` | `en_US.UTF-8`, `en_US.UTF-8`, `UTC` | Locale and time zone |
| `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE` | Both `/etc/ssl/certs/ca-certificates.crt` | System trust bundle |
| `NODE_USE_SYSTEM_CA`, `UV_SYSTEM_CERTS` | `1`, `true` | System certificates in Node.js and uv |

The last three rows come from the [base image](../docker/base.Dockerfile), and
MCP passes them on from the container environment. Agents handle
[proxy variables](mcp-tools.md#the-agents-home) in their own way. An overlay
build also has [`HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`](../templates/enterprise/docs/configuration.md#proxy)
and [`BASE_IMAGE`](../templates/enterprise/docs/configuration.md#pin-the-base-image).
