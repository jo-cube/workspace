# Configure the overlay

Use [the build and mount table](architecture.md) to check which changes
need a rebuild. Use `just up` to build and try them locally.

## Image selection

Both Bake and Compose use `REGISTRY:TAG` for the **result** of the build.
Put non-secret selections in `.env` beside the [justfile](../justfile).
Exported values take precedence.

| Name | Default | Effect |
| --- | --- | --- |
| `REGISTRY` | Placeholder in [Bake](../docker-bake.hcl) and [Compose](../compose.yaml) | Complete destination repository including the image name. Replace before pushing |
| `TAG` | `latest` | Tag of the company image |
| `BASE_IMAGE` | Empty override, so the [Dockerfile](../Dockerfile) selects `platform-latest` | Build input only. Overrides even a pinned base |

To try the smaller base for one build, run

```bash
BASE_IMAGE=ghcr.io/jo-cube/workspace:code-latest just build
```

This replaces the local result at the selected tag. Rebuild with your
normal settings before using that tag again.

### Pin the base image

For a repeatable deployment, [verify the base image](https://github.com/jo-cube/workspace/blob/main/docs/images.md#verify-an-image)
and copy its full digest. Set the default `ARG BASE_IMAGE` in the
Dockerfile to the image name followed by `@` and that digest. For example,
replace the ellipsis below with the verified hexadecimal value.

```dockerfile
ARG BASE_IMAGE=ghcr.io/jo-cube/workspace:platform-latest@sha256:…
```

Docker uses the digest even if the tag moves. Commit the pin, leave
`BASE_IMAGE` unset in CI and locally, and repeat verification to update it.

## CA certificates

Place one public PEM certificate per `.crt` file in
[`config/ca-certificates/`](../config/ca-certificates/README).
Keep private keys out. Supply the ignored files [before a CI build](architecture.md#build-in-ci).
Rebuild to update system trust. Clients with their own trust store,
including the SDKMAN JDK, may need a separate import.

## Proxy

Edit [`config/proxy.env`](../config/proxy.env). Use trusted shell
assignments that also work as a Compose environment file. Keep credentials
out. By default the file sets nothing.

| Names | Use |
| --- | --- |
| `HTTP_PROXY` and `http_proxy` | Proxy for HTTP requests |
| `HTTPS_PROXY` and `https_proxy` | Proxy for HTTPS requests |
| `NO_PROXY` and `no_proxy` | Comma-separated bypass list. Include `localhost` and `127.0.0.1` |

Keep both cases in sync. The build and push recipes source this file.
Bake passes the uppercase values as build arguments in both cases.
Compose also loads the file into the container environment.

Bash and zsh login and interactive shells source the installed file, even
with an existing home volume. Assignments there override inherited values.
User startup files can change them again. Shells that skip startup files
miss these defaults. Outside Compose, use `--env-file config/proxy.env`
with `docker run` for services and non-interactive commands that need it.

## Git

Edit [`config/git/gitconfig`](../config/git/gitconfig) and rebuild.
Review the existing branch, pull, push and line-ending defaults. Local
user and repository settings can override them. To check the system
default in an editor terminal, run `git config --system init.defaultBranch`.
The supplied file gives `main`.

## Package registries

Copy just the examples you need from [`config/registry/`](../config/registry/README).
For example, run

```bash
cp config/registry/pip.conf.example config/registry/pip.conf
cp config/registry/.npmrc.example config/registry/.npmrc
```

Set your endpoints and uncomment the relevant lines. Commit the active,
non-secret files so CI includes them. Point each client at its file.
For these two, put the following in `runtime-config/config.env`.

```bash
PIP_CONFIG_FILE=/etc/enterprise/registry/pip.conf
NPM_CONFIG_USERCONFIG=/etc/enterprise/registry/.npmrc
```

Use the literal placeholder `${NPM_TOKEN}` in `.npmrc` and supply the
value at runtime. A file that must contain a token belongs in a secret
mount. For example, point `NPM_CONFIG_USERCONFIG` at `/secrets/.npmrc`.
Docker registry mirrors and sign-in belong on the Docker host or CI runner.

## Workspace authentication

For local use put [browser credentials](https://github.com/jo-cube/workspace/blob/main/docs/settings.md#browser-logins)
in `runtime-config/config.env`. Treat this file as a root script. After
editing, run `docker compose restart workspace`. Use `secrets/` for
file-based secrets and point clients at their paths under `/secrets`.
In production supply these mounts or environment variables through your
platform's secret store. An overlay can also [generate the settings file at startup](https://github.com/jo-cube/workspace/blob/main/docs/settings.md#generate-settings-at-startup)
from a source the workload cannot change.

Check [all settings](https://github.com/jo-cube/workspace/blob/main/docs/settings.md) and
[who can reach the port](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#startup-rule).
Changing the bind address alone doesn't add a login or encryption.

## Agents over MCP

Before offering MCP, check [what is not prevented](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#what-is-not-prevented).
Token holders can run programs and transfer files as the agent. Restrict
the workspace network and keep credentials out of readable image files.

- Follow [MCP setup](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#switch-it-on-and-off)
  for each workspace. Check the [kernel](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#older-kernels)
  and [proxy](https://github.com/jo-cube/workspace/blob/main/docs/container-requirements.md#one-http-port).
- For a macOS bind mount, uncomment `- agent:/workspace/agent` in
  [Compose](../compose.yaml). Add `agent:` beside `home:` and `cache:`
  under the top-level `volumes:`. Run `just start` to apply it.
- Give users the [client instructions](https://github.com/jo-cube/workspace/blob/main/docs/mcp-clients.md).
  Review [extra folders](https://github.com/jo-cube/workspace/blob/main/docs/mcp-tools.md#share-a-folder)
  before sharing any. A login in a shared file gives the agent that login.
- To rule it out for every deployment,
  [remove the server at build time](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#forbid-it-in-a-downstream-image).

## Platform requirements

Keep the inherited entrypoint. Follow the [one-port deployment guide](https://github.com/jo-cube/workspace/blob/main/docs/container-requirements.md)
for HTTPS, root, capabilities, volumes and Kubernetes. Add tools, routes
and services through [`rootfs/`](../rootfs/README.md).

## Hardening

Both options are commented out in [Compose](../compose.yaml). Uncomment
the ones you need and run `just start` to recreate the service.

- `security_opt: ["no-new-privileges:true"]` disables sudo. On Kubernetes,
  use `allowPrivilegeEscalation: false`. Install system packages at build
  time. Tools that require privilege, such as packet capture, can fail.
  User installs and editor extensions still work. Check the
  [Jupyter login when using a hash](https://github.com/jo-cube/workspace/blob/main/docs/settings.md#browser-logins).
- `CS_DISABLE_PROXY=1` disables editor port previews. This also removes
  the preview route for [login callbacks](https://github.com/jo-cube/workspace/blob/main/docs/tools.md#logins-that-open-a-browser).
  Review the [risks of forwarded ports](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#forwarded-ports)
  before allowing scripts there.
