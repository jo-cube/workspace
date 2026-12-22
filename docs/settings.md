# Workspace settings

To change a login, [edit the mounted file](#where-to-set-values).
To change the host port or image, [configure the launcher](#image-and-port).
For a server, also check the [startup rule](architecture.md#startup-rule)
and [HTTPS proxy](container-requirements.md#one-http-port).

## Where to set values

| Where | What reads it | How to apply a change |
| --- | --- | --- |
| `.env` beside the `justfile` or exported shell variables | `just` and Compose. Exported values win. Only selected variables reach the container | Run `just start` with the same flavor again |
| Container environment | The entrypoint and services. Use your platform's secret store for credentials | Recreate the container with the new values |
| `/etc/workspace/config.env` inside the container | The startup script, once per start | Restart the container. With Compose, run `docker compose restart workspace` |

For the [Docker example](../README.md#try-it-on-your-laptop) edit
`my-workspace-config/config.env` and run `docker restart my-workspace`.
Both Compose launchers mount `runtime-config/` read-only at `/etc/workspace`.
They exclude its contents and `.env` from Git and the build context.
`just start` can leave an unchanged container running after a file edit.

**Treat `config.env` as a root script.** Startup sources it as root.
Allow only trusted writers. Use one shell assignment per line. Single
quotes protect literal values such as hashes containing `$`, provided the
value contains no single quote. Use an absolute path for a custom mount.
Keep credentials out of the image, Git, commands and logs. People with
access to Docker can inspect container environment variables.

### Generate settings at startup

Set `WORKSPACE_CONFIG_FILE=/run/login/config.env` in the **container
environment**. Have an executable [overlay step](architecture.md#startup-step)
such as `/etc/cont-init.d/50-login` write that file. On each start,
[`access`](../config/s6/access/) waits for all `cont-init.d` steps to finish,
then runs [`decide-access.sh`](../scripts/decide-access.sh) to read the file
once. The built-in services wait for `access`.

Only trusted writers may change the generator, the file or its upstream
data. Even a root-only file is unsafe if the workload or an MCP agent can
write to the source store. An agent could plant a `HASHED_PASSWORD` there
and take over the editor on the next start.

- Fetch with a short timeout. Validate required values and allow only
  expected names. Use a shell quoting function for each value. Keep tracing
  off. Keep credentials for the store out of the [browser environment](#services).
- Write a fresh file with mode `0600` in a root-owned directory with mode
  `0700`. Rename it into place in that directory. On any failure, exit
  nonzero so startup stops. Never fall back to an old file. An explicit
  path must be readable, but even an empty file passes that check.

## Image and port

These are launcher settings. Both launchers pass the bind address into
the container. Putting it in `config.env` cannot change the published port
or the startup decision.

| Name | Default | Effect |
| --- | --- | --- |
| `FLAVOR` | `code` | Main launcher only. A recipe argument such as `just start full` wins |
| `REGISTRY` | `ghcr.io/jo-cube` | Main launcher appends `/workspace`. The [template](../templates/enterprise/docs/configuration.md#image-selection) takes a complete image repository instead |
| `TAG` | `latest` | Main launcher builds, pulls and starts `<flavor>-<tag>`. The template uses the tag directly |
| `WORKSPACE_PORT` | `8080` | Host port mapped to container port 8080 |
| `WORKSPACE_BIND_ADDRESS` | `127.0.0.1` with Compose, unset with plain Docker | Host interface for Compose. In the container this tells startup how you published the port |
| `COMPOSE_FILE` | Compose discovers `compose.yaml` here | Selects Compose files, including the [optional agent volume](mcp.md#macos) |

## Browser logins

Both launchers forward the settings in this table and the [MCP table](#mcp-access).
For each name, a **non-empty** container value wins over the same name
in `config.env`. An empty value leaves the file setting in effect.
Choose `WORKSPACE_CONFIG_FILE` before startup, through Compose or the
container environment.

| Name | Default | Effect |
| --- | --- | --- |
| `WORKSPACE_CONFIG_FILE` | `/etc/workspace/config.env` | Optional if left at the implicit default. An explicitly selected unreadable file stops startup |
| `PASSWORD` | Unset | Password for code-server. Also used by JupyterLab if neither a hash nor a separate token is set |
| `HASHED_PASSWORD` | Unset | code-server password hash. Takes priority over plaintext across sources |
| `JUPYTER_TOKEN` | Unset | Separate JupyterLab login. Also supplies the editor password when neither password option is set |
| `WORKSPACE_ALLOW_NO_AUTH` | Off | `true` lets anyone who can reach the port use the apps without a login if no credential is set. Only for an [isolated login proxy](architecture.md#startup-rule) |

One credential switches **both** applications to login mode. With a hash
and no Jupyter token, startup generates a fresh token each time. In `full`,
read it in the editor terminal with `sudo cat /run/workspace/jupyter-token`.
Set `JUPYTER_TOKEN` yourself if sudo is disabled.

With the editor enabled and both password settings non-empty, the startup
log names the source of each and says which wins. Startup doesn't inspect
code-server's own `config.yaml`. A hash there can also override a plaintext
password. Remove stale hashes when changing how you log in.

The Jupyter service passes the effective token as an application argument
inside the process, overriding Jupyter's own token configuration.

## MCP access

| Name | Default | Effect |
| --- | --- | --- |
| `MCP_TOKEN` | Unset, MCP off | Requests [MCP startup](mcp.md#switch-it-on-and-off). Use a separate random bearer token of at least 32 characters. Allowed characters are ASCII letters, digits and `. _ ~ + / = -` |
| `MCP_MAX_WAIT_SECONDS` | `50` | Maximum [wait per call](mcp-tools.md#commands-and-jobs), a whole number from 1 to 50. Invalid values give a startup warning and use 50 |
| `MCP_READ_PATHS` | Empty | Extra [folders](mcp.md#open-more-folders-to-it) to read, separated by colons |
| `MCP_WRITE_PATHS` | Empty | Extra folders to read and write, separated by colons |
| `WORKSPACE_ALLOW_PORT_SCRIPTS` | Off | `true` removes the [browser restrictions on forwarded ports](mcp.md#forwarded-ports) while MCP is on. A page there can take over your session |

MCP requires browser login mode even behind a login proxy. Each enabled
application's effective plaintext login must have at least **20 characters**.
The check accepts a hash without inspecting the underlying password. Use a
long random one. The token must differ from the password and Jupyter token.
A token by itself never opens the editor. Use different credentials per
workspace and [read the risks](mcp.md#what-is-not-prevented) before sharing access.

## Services

Set these flags in the **container environment**. For Compose, add them to
`services.workspace.environment`. By default the launchers don't pass these
flags from `.env` into the container. Only the exact value `true` enables an `ENABLE_` flag.

| Name | Image default | Effect |
| --- | --- | --- |
| `ENABLE_CODE` | `true` | Runs code-server and probes it. Disabling it leaves the dashboard link and proxy route in place, so `/code/` can return 502 |
| `ENABLE_JUPYTER` | `true` in `full`, `false` elsewhere | Runs, routes and probes JupyterLab. Enabling it cannot install JupyterLab in a smaller image |
| `CS_DISABLE_PROXY` | Unset | Set to `1` to [disable code-server's port previews](https://coder.com/docs/code-server/FAQ), including [browser login callbacks](tools.md#logins-that-open-a-browser) through those paths |

Startup ignores `ENABLE_CODE` and `ENABLE_JUPYTER` in `config.env`.

Other assignments in `config.env` go to the browser applications. They
don't configure Caddy, Docker health checks or `just exec`. Startup
restores the image `PATH`. The editor service drops
`JUPYTER_TOKEN`, Jupyter drops the password variables and removes its
token before starting notebooks, and both drop `MCP_TOKEN`. Treat other
variables as visible to code you run. JupyterLab hides proxy credentials
in its extension manager startup message. Notebooks still inherit the
proxy variables. [Agent commands](mcp-tools.md#the-agents-home)
start with their own environment.

## Shell defaults

The [shell profile](../config/profile.d/workspace.sh) fills in missing
or empty values and adds existing tool directories to `PATH`. Changing
a path doesn't install or move a tool.

| Names | Defaults, in order | Used for |
| --- | --- | --- |
| `EDITOR`, `VISUAL`, `PAGER` | `nvim`, `nvim`, `less` | Editing and paging |
| `STARSHIP_CONFIG` | `/etc/starship.toml` | Prompt |
| `UV_CACHE_DIR`, `UV_TOOL_DIR`, `UV_TOOL_BIN_DIR` | `/cache/uv`, `/opt/uv-tools`, `/opt/uv-tools/bin` | uv downloads, tools and launchers |
| `GOPATH`, `GRADLE_USER_HOME` | `/cache/go`, `/cache/gradle` | Go and Gradle data |
| `SDKMAN_DIR`, `FNM_DIR` | `/opt/sdkman`, `/opt/fnm` | JVM and Node.js tool managers |
| `RUSTUP_HOME`, `CARGO_HOME` | `/opt/rust/rustup`, `/opt/rust/cargo` | Rust toolchains and packages |
| `LANG`, `LC_ALL`, `TZ` | `en_US.UTF-8`, `en_US.UTF-8`, `UTC` | Image locale and time zone |
| `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE` | Both `/etc/ssl/certs/ca-certificates.crt` | System trust bundle |
| `NODE_USE_SYSTEM_CA`, `UV_SYSTEM_CERTS` | `1`, `true` | Use system certificates in Node.js and uv |

Locale and trust defaults come from the [base image](../docker/base.Dockerfile).
The MCP launcher passes those through from the container environment.
See [the agent's home](mcp-tools.md#the-agents-home) for proxy handling.
For overlay builds, see [`HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY`](../templates/enterprise/docs/configuration.md#proxy)
and [`BASE_IMAGE`](../templates/enterprise/docs/configuration.md#pin-the-base-image).
