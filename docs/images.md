# Images

## Supported images

| Use case | Image |
|----------|-------|
| Browser IDE and core tools | `code` |
| Multi-language and platform development | `platform` |
| Notebooks, debugging, and security work | `full` |

### code

Includes:

- Ubuntu 26.04 LTS
- Non-root `dev` user with sudo
- Core shell, editor, Git, network, and productivity tools
- Caddy reverse proxy and s6-overlay
- code-server at `/code/`

### platform

Everything in `code` plus:

- Python 3.15 via uv
- Java 25 (Temurin), Kotlin, and Gradle via SDKMAN
- Go 1.27
- Rust stable
- Node.js 26
- Kubernetes tools: kubectl, Helm, k9s, stern, kubectx, kubens
- HTTP/gRPC/WebSocket clients: curl, xh, grpcurl, websocat, and oha and ganda for load
  tests and many requests in parallel
- PostgreSQL, Redis, DuckDB, Kafka, S3, and RocksDB clients
- Git and stream-processing helpers

### full

Everything in `platform` plus:

- JupyterLab at `/lab`
- Python, Bash, Rust, Go, and Kotlin kernels
- gdb, strace, ltrace, valgrind, tcpdump
- Trivy and Gitleaks
- hyperfine and sqlite3

## Image selection

Runtime image names are `ghcr.io/jo-cube/workspace:<flavor>-<tag>`, for example
`code-latest` or `full-1.3.0`. `TAG` defaults to `latest`. Local builds and
published releases use the same naming scheme.

To run a specific release, put your selection in `.env`:

```dotenv
FLAVOR=platform
TAG=1.3.0
REGISTRY=ghcr.io/jo-cube
```

```bash
just start
```

`just start` uses the local image if present, otherwise downloads it. It never
builds: `just build` builds the image from this checkout, and `just up` builds and
starts it. `just pull` downloads the image even if it is present, which refreshes
a moving tag and replaces a local build of the same name.
An explicit flavor argument overrides `FLAVOR`; exported variables override
`.env`. Direct Bake invocations use exported variables, so use `just build`
when you want `.env` selection applied.

## Verify an image

Releases from `v2.0.0` on carry signed provenance. This command checks that an
image was published by this repository's release workflow:

```bash
gh attestation verify oci://ghcr.io/jo-cube/workspace:full-2.0.0 \
  --repo jo-cube/workspace \
  --signer-workflow jo-cube/workspace/.github/workflows/release-images.yml
```

It needs the [GitHub CLI](https://cli.github.com), logged in to any account, and
fails if the image has no valid signature. Tags can move: to run exactly what you
checked, use the digest that the command prints, as
`ghcr.io/jo-cube/workspace@sha256:…`.

## Internal build layers

The Bake graph uses `base-core`, `code-core`, `polyglot-core`,
`platform-core`, and `full-core` to preserve expensive build cache. These are
implementation details and are not published or supported as runtime images.

## Build and run

```bash
just build code
just build platform
just build full
just build-all

just up platform   # build and start
```

Add another supported image only when it serves a distinct user group and can
be included in CI, smoke tests, releases, and documentation.
