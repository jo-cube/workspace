# Configuration guide

## Image selection

Set non-secret image selection in `.env`:

```dotenv
REGISTRY=registry.internal.example.com/workspace
TAG=latest
```

The Just commands load this file for both Bake and Compose. Exported variables
take precedence. `just build` builds `${REGISTRY}:${TAG}` from `BASE_IMAGE`;
`just pull` downloads it; `just start` waits for it to be healthy, building only
if it is missing locally. `just up` always rebuilds before starting.

### Pin the base image

The default in the `Dockerfile` follows `platform-latest`, so two builds can
start from different images. For real use, pin a release:

1. Check that the release comes from its repository's release workflow. Releases
   from `2.0.0` on are signed; the command needs the [GitHub CLI](https://cli.github.com)
   and prints the digest:

   ```bash
   gh attestation verify oci://ghcr.io/jo-cube/workspace:platform-<version> \
     --repo jo-cube/workspace \
     --signer-workflow jo-cube/workspace/.github/workflows/release-images.yml
   ```

2. Put the version and that digest in the `Dockerfile`, and commit it:

   ```dockerfile
   ARG BASE_IMAGE=ghcr.io/jo-cube/workspace:platform-<version>@sha256:<digest>
   ```

Docker uses the digest; the version is for the reader. To update, repeat both
steps. `BASE_IMAGE` in `.env` or the environment overrides the pin: use it to try
another base, not to pin, because `.env` is not in Git and CI would not see it.

## CA certificates

Place `.crt` files in `config/ca-certificates/`. They are added to the system trust store at build time. Rebuild after changing certificates; the Compose configuration mount does not refresh system trust. Clients with their own trust store, such as the SDKMAN JDK, require separate trust configuration.

```bash
config/ca-certificates/
├── root-ca.crt
└── issuing-ca.crt
```

Real certificate files are gitignored. If CI stores them as secrets, write them into this directory before `just build`. Debian's `update-ca-certificates` expects certificate files in this directory to end in `.crt`; the basename is yours.

```bash
install -m 0644 "$CI_TRUST_BUNDLE" config/ca-certificates/root-ca.crt
just build
```

## Proxy

Edit `config/proxy.env` with env-file syntax:

```bash
HTTP_PROXY=http://proxy.internal.example.com:8080
HTTPS_PROXY=http://proxy.internal.example.com:8080
NO_PROXY=localhost,127.0.0.1,.internal.example.com
http_proxy=http://proxy.internal.example.com:8080
https_proxy=http://proxy.internal.example.com:8080
no_proxy=localhost,127.0.0.1,.internal.example.com
```

`just build` sources this file for build proxy arguments. Compose injects it
into the container environment. Bash and zsh login and interactive shells also
source `/etc/enterprise/proxy.env`, including with an existing home volume;
assignments in that file override inherited shell values. Later user startup
files can override these defaults. Shells that disable startup files opt out.

Outside Compose, pass `--env-file config/proxy.env` to `docker run` when services
or non-login, non-interactive commands need proxy variables. Use trusted
assignment-only content compatible with shell and env-file syntax, and keep
proxy credentials out of it.

## Workspace authentication

Put optional code-server and Jupyter credentials in
`runtime-config/config.env`:

```bash
PASSWORD='change-me'
```

This protects code-server and JupyterLab; add `JUPYTER_TOKEN` for a separate
JupyterLab login. The [startup rule](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#startup-rule)
describes who can reach the workspace with and without a credential, and
`WORKSPACE_ALLOW_NO_AUTH` for use behind your own login proxy.

The directory is gitignored, excluded from the Docker build context, and
mounted read-only at `/etc/workspace/`. Non-empty environment values
override matching file variables, but code-server hashes take priority over
plaintext passwords across sources. Empty environment values do not clear file
credentials.

## Git

Edit `config/git/gitconfig` for enterprise defaults and rebuild to update
`/etc/gitconfig`. Mounting `config/` does not replace this system file. Normal
Git user and repository configuration can override these defaults:

```ini
[http]
    sslCAInfo = /etc/ssl/certs/ca-certificates.crt
    proxy = http://proxy.internal.example.com:8080

[url "https://github.internal.example.com/"]
    insteadOf = gh:
```

## Package registries

Place endpoints and mirrors in `config/registry/`:

```
config/registry/
├── .npmrc.example
├── pip.conf.example
├── maven-settings.xml.example
├── gradle-init.gradle.example
├── cargo-config.toml.example
└── go.env.example
```

Copy examples to real filenames when you want them active, and commit those
files: CI builds from a clean checkout, so an ignored file would be missing from
the image without an error.

**Never put a token in them.** They are in Git and in the image. `.npmrc` can name
a variable, as the example does: write `${NPM_TOKEN}` literally, and npm reads the
variable when it runs. Set it in `runtime-config/config.env`, which reaches editor
terminals and notebooks. A file that must contain a token belongs in `secrets/`; for
example, set `NPM_CONFIG_USERCONFIG=/secrets/.npmrc`.

```bash
cp config/registry/pip.conf.example config/registry/pip.conf
cp config/registry/.npmrc.example config/registry/.npmrc
```

Point tools at active files through compose, CI, or your shell:

```bash
PIP_CONFIG_FILE=/etc/enterprise/registry/pip.conf
NPM_CONFIG_USERCONFIG=/etc/enterprise/registry/.npmrc
GOENV=/etc/enterprise/registry/go.env
mvn -s /etc/enterprise/registry/maven-settings.xml ...
```

Docker registry mirrors and auth usually belong on the host Docker daemon or CI runner, not inside this image. Keep auth tokens in Docker credentials, CI secrets, or `/secrets/`.

## Secrets

Create a `secrets/` directory (gitignored) for runtime secrets:

```
secrets/
├── vault-token
├── ssh-key
└── registry-auth.json
```

Mounted read-only at `/secrets/` in the container.

## Agents over MCP

MCP lets an agent on a person's laptop, such as Claude Code or Codex, run commands in the
workspace as a separate user and move files both ways. It is off until you set
`MCP_TOKEN`. [Agents over MCP](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md) describes
it; this section has what matters when you run it for others.

**Switch it on**

1. Set a login, such as `PASSWORD`, with at least 20 characters (`openssl rand -hex 16`).
   `WORKSPACE_ALLOW_NO_AUTH` is not enough.
2. Set `MCP_TOKEN` to the output of `openssl rand -hex 32`, one per workspace. It is a secret
   like the password: put it in `runtime-config/config.env` or your platform's secret store,
   never in the image or in Git.
3. On macOS, add the volume that `compose.yaml` shows as a comment.
4. Restart. The log says `MCP is on at /mcp`, or why not.
5. Each person [connects their client](https://github.com/jo-cube/workspace/blob/main/docs/mcp-clients.md).

**It needs** a Linux kernel with Landlock, 5.13 or newer, on the machine that runs the
container. Before 6.2, [some programs](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#older-kernels)
of the agent fail. The container itself needs nothing beyond the
[usual requirements](https://github.com/jo-cube/workspace/blob/main/docs/container-requirements.md).

**A proxy in front** must

- pass on the `Authorization` header, for `/mcp` and `/mcp/file`, and not ask for a browser login there;
- send `X-Forwarded-Proto: https` and keep the `Host` header, or the addresses for file transfers are wrong;
- allow requests of at least 60 seconds, because a tool call waits up to 50;
- allow large and long requests if people move large files. Otherwise they have to
  [split them](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#move-files).

**Limit it:** by default the agent has only its own folder. `MCP_READ_PATHS` and `MCP_WRITE_PATHS`
[open more](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#open-more-folders-to-it).
A configuration file with a login in such a folder gives the agent that login. The agent uses the
container's network, so restrict that on your platform if it must not reach everything.

**Do not build files with mode `0666` or `0777` into the image:** with a newer kernel, the agent
[can empty them](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#what-is-not-prevented).

**What you accept** by switching it on: whoever has the token can run any program in the container
as the user `agent`, use its network, CPU, memory, and disk, and copy files out of the agent's folders.
What they cannot reach, and what is not prevented, is in
[Agents over MCP](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#what-it-cannot-reach).

**Forbid it** for everyone, whatever variables are set, in the `Dockerfile`:

```dockerfile
RUN rm /usr/local/libexec/workspace-mcp
```

## Platform requirements

The container must start as root, with the capabilities `SETUID`, `SETGID`, `CHOWN`,
and `KILL`, and with the image's `ENTRYPOINT`. If your platform restricts containers, read
[container requirements](https://github.com/jo-cube/workspace/blob/main/docs/container-requirements.md),
which has a Kubernetes `securityContext`.

## Hardening

Both are off by default, because each takes something away. Uncomment them in
`compose.yaml`, or set the same on your platform:

- **No sudo:** `security_opt: ["no-new-privileges:true"]`, on Kubernetes
  `allowPrivilegeEscalation: false`. `dev` can no longer become root, so
  `apt install`, `tcpdump`, and editing `/etc` stop working; install what people
  need in the image. Editor extensions and uv, npm, cargo, and SDKMAN installs
  still work. If you use `HASHED_PASSWORD`, also set `JUPYTER_TOKEN` to log in to
  JupyterLab: only root can read the generated token.
- **No port previews:** `CS_DISABLE_PROXY=1`. code-server shows programs that listen
  on a port under `/code/proxy/<port>/`, on the same origin as the editor and
  JupyterLab. A script in such a page can therefore use both with your session, so while
  MCP is on, these pages
  [run no scripts](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#forwarded-ports)
  even without this setting. With it, a
  [login that ends at `localhost`](https://github.com/jo-cube/workspace/blob/main/docs/tools.md#logins-that-open-a-browser)
  can come back only through `curl`.

## Environment variables

| Variable | Purpose |
|----------|---------|
| `HTTP_PROXY` / `HTTPS_PROXY` | Corporate proxy |
| `NO_PROXY` | Proxy bypass list |
| `NPM_TOKEN` | npm registry auth |
| `MCP_TOKEN` | Switches on [MCP](#agents-over-mcp) |
| `MCP_READ_PATHS` / `MCP_WRITE_PATHS` | More folders for the agent, separated by colons |
| `WORKSPACE_ALLOW_PORT_SCRIPTS` | `true` lets pages on forwarded ports run scripts and set cookies while MCP is on, [at a risk](https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#forwarded-ports) |
| `PIP_INDEX_URL` | Python package index |
| `VAULT_ADDR` | HashiCorp Vault address |
| `VAULT_TOKEN` | Vault auth (prefer /secrets/ mount) |
