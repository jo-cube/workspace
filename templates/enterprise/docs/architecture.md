# Architecture

## Overlay model

The enterprise overlay does not build from scratch. It layers enterprise-specific configuration on top of a generic workspace image:

```
ghcr.io/jo-cube/workspace:platform-latest   (generic base)
└── enterprise overlay
    ├── CA certificates
    ├── proxy configuration
    ├── Git enterprise defaults
    ├── registry configuration
    └── rootfs/: tools, startup steps, services, routes, health checks
```

## Build-time vs runtime configuration

| Concern | When applied | How |
|---------|-------------|-----|
| CA certificates | Build time | `config/ca-certificates/` + `update-ca-certificates` |
| Git defaults | Build time | COPY to /etc/gitconfig |
| Proxy settings | Build and runtime | build args, compose env file, /etc/profile.d |
| Registry config | Build and runtime | `config/registry/`, copied to `/etc/enterprise/registry/` and mounted there by Compose |
| Files in `rootfs/` | Build time | COPY to the same path |
| Registry credentials | Runtime | environment, Docker credentials, or /secrets/ |
| App authentication | Runtime | `/etc/workspace/config.env` read-only mount |
| Secrets | Runtime | /secrets/ read-only mount |

## Security

- No secrets baked into images
- Non-secret CA, proxy, Git, and registry defaults are baked into the overlay
- Proxy URLs use placeholders in version control
- Secrets are mounted read-only at `/secrets/`
- App credentials are mounted read-only at `/etc/workspace/`, not baked
- Registry credentials should come from environment or secret mounts
- Compose publishes to host loopback unless the operator opts into another bind address
- Without a credential, the port is closed to other machines ([startup rule](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#startup-rule))

The inherited `/home/dev` volume is user state. Image dotfiles seed it once;
managed enterprise defaults belong under `/etc` so image updates can apply them.

## Extending

Drop tools, startup steps, services, browser routes, and health checks into
[`rootfs/`](../rootfs/README.md), then rebuild. The build fails if a route file has an
error. Install packages with the smallest practical Dockerfile step.

## CI/CD pattern

```yaml
# Example CI build
steps:
  - name: Build enterprise overlay
    run: |
      install -m 0644 "$CI_TRUST_BUNDLE" config/ca-certificates/root-ca.crt
      REGISTRY=registry.internal.example.com/workspace \
        BASE_IMAGE=ghcr.io/jo-cube/workspace:platform-latest \
        docker buildx bake enterprise --push
```

Compose is only the local runtime launcher. Use `just start` to build only when the local image is missing, or `just up` to rebuild explicitly.
