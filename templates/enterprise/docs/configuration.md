# Configure the overlay

This page describes the files and settings of the template. Some changes need a
rebuild, and others take effect through a mount.
[What goes into the image](architecture.md) shows which. `just up` builds and
starts the result locally.

## Image selection

Bake and Compose both use `REGISTRY:TAG` for the **result** of the build. A
selection without secrets can be kept in `.env` beside the
[justfile](../justfile). Exported values take precedence.

| Name | Default | Effect |
| --- | --- | --- |
| `REGISTRY` | A placeholder in [Bake](../docker-bake.hcl) and [Compose](../compose.yaml) | Complete repository for the result, including the image name. Replace it before you push |
| `TAG` | `latest` | Tag of the company image |
| `BASE_IMAGE` | Empty, so the [Dockerfile](../Dockerfile) selects `platform-latest` | Used only for the build. It overrides even a pinned base |

This builds once with the smaller base:

```bash
BASE_IMAGE=ghcr.io/jo-cube/workspace:code-latest just build
```

The result replaces the local image with the selected tag. Before you use that tag
again, rebuild with your normal settings.

### Pin the base image

A deployment is repeatable only if the base image doesn't change unnoticed.
[Verify the base image](https://github.com/jo-cube/workspace/blob/main/docs/images.md#verify-an-image)
and put its full digest into the default `ARG BASE_IMAGE` of the Dockerfile, in
place of the ellipsis:

```dockerfile
ARG BASE_IMAGE=ghcr.io/jo-cube/workspace:platform-latest@sha256:…
```

Docker then uses the digest, even if the tag moves. The pin belongs in Git, and
`BASE_IMAGE` stays unset in CI and locally. For an update, verify the new image and
replace the digest.

## CA certificates

[`config/ca-certificates/`](../config/ca-certificates/README) holds public
certificates in PEM format, one in each `.crt` file, and never private keys. Git
ignores these files, so a CI job has to [supply them before the build](architecture.md#build-in-ci).
A change needs a rebuild. Programs with a trust store of their own, including the
JDK from SDKMAN, may need a separate import.

## Proxy

[`config/proxy.env`](../config/proxy.env) contains the proxy settings and by
default sets nothing. The file is read by a shell and by Compose, so it can hold
only plain assignments that work in both. It is part of the image and must not
contain credentials.

| Names | Use |
| --- | --- |
| `HTTP_PROXY` and `http_proxy` | Proxy for HTTP requests |
| `HTTPS_PROXY` and `https_proxy` | Proxy for HTTPS requests |
| `NO_PROXY` and `no_proxy` | Hosts to reach directly, separated by commas. `localhost` and `127.0.0.1` have to be among them |

Programs differ in which spelling they read, so keep both the same. The build and
push recipes read the file, and Bake passes the uppercase values to the build in
both spellings. Compose also loads the file into the container environment.

In the container, the [shell hook](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#shell-settings)
reads the installed file, and its assignments override inherited values. Services
and commands without a shell don't read it. If they need the proxy outside
Compose, start the container with `--env-file config/proxy.env`.

## Git

[`config/git/gitconfig`](../config/git/gitconfig) becomes the system
configuration. It already contains defaults for the first branch, pull, push and
line endings, which are worth a review. The settings of a user or a repository
can override them. A change needs a rebuild, and in the editor's terminal
`git config --system init.defaultBranch` shows the result. With the file as
supplied, that is `main`.

## Package registries

[`config/registry/`](../config/registry/README) has examples for several clients.
Copy those that you need, for example:

```bash
cp config/registry/pip.conf.example config/registry/pip.conf
cp config/registry/.npmrc.example config/registry/.npmrc
```

Set your endpoints and uncomment the relevant lines. The active files contain no
secrets and belong in Git, so that CI includes them. Each client also has to know
where its file is. For these two, `runtime-config/config.env` can say so:

```bash
PIP_CONFIG_FILE=/etc/enterprise/registry/pip.conf
NPM_CONFIG_USERCONFIG=/etc/enterprise/registry/.npmrc
```

`.npmrc` should contain the literal placeholder `${NPM_TOKEN}`, with the value
supplied at run time. A file that has to contain the token itself belongs in a
secret mount, and `NPM_CONFIG_USERCONFIG` then points to `/secrets/.npmrc`, for
example. Mirrors and logins for Docker registries are a matter of the Docker host
or the CI runner.

## Workspace authentication

For local use, [browser credentials](https://github.com/jo-cube/workspace/blob/main/docs/settings.md#browser-logins)
go into `runtime-config/config.env`. Root runs this file as a script at each start,
so only trusted people should be able to write to it. After a change, run
`docker compose restart workspace`. Secrets that are files can be placed in
`secrets/`, and clients find them under `/secrets`.

In production, the secret store of your platform can supply the same mounts or
environment variables. An overlay can also
[generate the settings file at startup](https://github.com/jo-cube/workspace/blob/main/docs/settings.md#generate-settings-at-startup),
from a source that the workload can't change.

The main documentation lists [all settings](https://github.com/jo-cube/workspace/blob/main/docs/settings.md)
and explains [who can reach the port](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#startup-rule).
A different bind address alone adds neither a login nor encryption.

## Agents over MCP

Whoever holds the token can run programs and transfer files as the agent. Before
you offer MCP to others, read
[what is not prevented](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#what-is-not-prevented),
restrict the network of the workspace, and keep credentials out of files in the
image that everyone can read.

- **Setup.** Each workspace is [set up](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#switch-it-on-and-off)
  on its own. The [kernel](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#older-kernels)
  and the [proxy in front](https://github.com/jo-cube/workspace/blob/main/docs/container-requirements.md#one-http-port)
  have to be suitable.
- **Folders mounted from macOS.** The agent needs a volume. Uncomment
  `- agent:/workspace/agent` in [Compose](../compose.yaml), add `agent:` beside
  `home:` and `cache:` under the top-level `volumes:`, and run `just start`.
- **Users.** They need the [client instructions](https://github.com/jo-cube/workspace/blob/main/docs/mcp-clients.md).
  Review [extra folders](https://github.com/jo-cube/workspace/blob/main/docs/mcp-tools.md#share-a-folder)
  before you share any, because a login in a shared file gives the agent that
  login.
- **Ruling it out.** If no deployment should have MCP,
  [remove the server at build time](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#forbid-it-in-a-downstream-image).

## Platform requirements

The [one-port deployment guide](https://github.com/jo-cube/workspace/blob/main/docs/container-requirements.md)
applies to your image as well. It covers HTTPS, root and capabilities, volumes and
Kubernetes. The inherited entrypoint has to stay. Tools, routes and services
belong in [`rootfs/`](../rootfs/README.md).

## Hardening

[Compose](../compose.yaml) contains two options as comments. After you uncomment
one, `just start` recreates the container with it.

- **`security_opt: ["no-new-privileges:true"]`** disables `sudo`. On Kubernetes,
  the equivalent is `allowPrivilegeEscalation: false`. System packages then have to
  be installed at build time, and tools that need privileges, such as packet
  capture, can fail. User installs and editor extensions still work. With a
  password hash, the
  [Jupyter login](https://github.com/jo-cube/workspace/blob/main/docs/settings.md#browser-logins)
  needs attention.
- **`CS_DISABLE_PROXY=1`** disables the editor's forwarded ports. This also closes
  the way for [login callbacks](https://github.com/jo-cube/workspace/blob/main/docs/tools.md#logins-that-open-a-browser).
  If you keep these ports, read about
  [their risks](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#forwarded-ports)
  before you allow scripts there.
