# enterprise

Enterprise overlay for the generic workspace images. Use this as a small template for corporate trust, proxy, registry, Git, and internal-tool defaults.

Requires Docker with Compose `up --wait` support and Just 1.54 or newer.

## Quick start

```bash
# Start, building only if the local enterprise image is missing
just start

# Shell access
just shell

# Rebuild and start
just up

# Build once with a different supported base
BASE_IMAGE=ghcr.io/jo-cube/workspace:full-latest just build
```

## What this adds

| Feature | Path / mechanism |
|---------|-----------------|
| CA certificates | `config/ca-certificates/*.crt` → system trust store |
| Proxy config | `config/proxy.env` → build args, Compose env, Bash/zsh login and interactive shells |
| Git defaults | `config/git/gitconfig` → `/etc/gitconfig` |
| Tools, startup steps, services, routes, health checks | Files in [`rootfs/`](rootfs/README.md) → same path in the image |
| Packages | Small Dockerfile additions |
| Registry config | `config/registry/` → `/etc/enterprise/registry/` |
| App runtime config | `runtime-config/` → `/etc/workspace/:ro` (not committed) |
| Secrets | `./secrets/` → `/secrets/:ro` (not committed) |

## Commands

```bash
just                    # show all commands
just build              # build enterprise image
just start              # start, build only if image is missing
just up                 # rebuild + start
just down               # stop
just shell              # open zsh
just logs               # follow logs
just push               # push to enterprise registry
just pull               # download the selected enterprise image
just exec git status    # run as dev; stdin and exit status pass through
just status             # container state and Docker health
just health             # proxy and enabled browser services
just doctor             # tools, services, and filesystem checks
just reset              # remove home/cache volumes, keep workspace files; asks first
```

`just start` and `just up` wait for service readiness. All commands load `.env`
and honor exported shell overrides. Set `REGISTRY` (the complete enterprise
image repository), `TAG`, and `BASE_IMAGE` there; the selected runtime image is
`${REGISTRY}:${TAG}`. To use a published enterprise image, run `just pull` then
`just start`. `BASE_IMAGE` is used only when building the overlay;
[pin it](docs/configuration.md#pin-the-base-image) for real use.

## Configuration

1. Place public CA certificates in `config/ca-certificates/`. CI can materialize secret-managed files there before build.
2. Edit `config/proxy.env` with non-secret proxy URLs.
3. Edit `config/git/gitconfig` for internal GitHub or enterprise Git hosting.
4. Copy registry examples in `config/registry/` to real filenames, edit endpoints, and commit them without credentials.
5. Add internal tools and services as files in [`rootfs/`](rootfs/README.md), and packages with the smallest practical Dockerfile step.
6. Put code-server or Jupyter credentials in `runtime-config/config.env`; use
   `secrets/` or your platform secret store for file-based secrets. Neither
   directory is sent in the Docker build context.

Compose publishes port 8080 to host loopback by default. To publish it
elsewhere, set `WORKSPACE_BIND_ADDRESS` and a credential, and put it behind
an HTTPS proxy that sends `X-Forwarded-Proto`. Without a
credential the [startup rule](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#startup-rule)
keeps the port closed.
The `just` start commands make the workspace bind root writable for `dev`; use
a deployment-specific UID or mount policy on a multi-user host.

## Documentation

- [Architecture](docs/architecture.md)
- [Configuration guide](docs/configuration.md)
- [Platform requirements](docs/configuration.md#platform-requirements): user, capabilities, Kubernetes

## Agent notes

- Keep this as a template. Do not invent company-specific endpoints, names, tools, or policies.
- Keep secrets out of images and examples.
- Build with `docker buildx bake` or `just`; do not use `docker compose up --build`.
- Prefer the root generic workspace image module for reusable tools. Put enterprise-only additions here.
