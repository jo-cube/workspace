# Configuration guide

## Image selection

Set non-secret image selection in `.env`:

```dotenv
REGISTRY=registry.internal.example.com/workspace
TAG=latest
BASE_IMAGE=ghcr.io/jo-cube/workspace:platform-latest
```

The Just commands load this file for both Bake and Compose. Exported variables
take precedence. `just build` builds `${REGISTRY}:${TAG}` from `BASE_IMAGE`;
`just pull` downloads it; `just start` waits for it to be healthy, building only
if it is missing locally. `just up` always rebuilds before starting.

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

Place non-secret configuration in `config/registry/`:

```
config/registry/
├── .npmrc.example
├── pip.conf.example
├── maven-settings.xml.example
├── gradle-init.gradle.example
├── cargo-config.toml.example
└── go.env.example
```

Copy examples to real filenames when you want them active:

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

## Environment variables

| Variable | Purpose |
|----------|---------|
| `HTTP_PROXY` / `HTTPS_PROXY` | Corporate proxy |
| `NO_PROXY` | Proxy bypass list |
| `NPM_TOKEN` | npm registry auth |
| `PIP_INDEX_URL` | Python package index |
| `VAULT_ADDR` | HashiCorp Vault address |
| `VAULT_TOKEN` | Vault auth (prefer /secrets/ mount) |
