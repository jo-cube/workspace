# Build a company workspace

Copy this directory, including the hidden files, into your own repository.
The overlay adds company defaults to a published workspace image. It can
install certificates, proxy and Git settings, registry configuration and
your own tools. Users open the editor and terminal in a browser on one port.

## Try it locally

Use Docker with Buildx, Compose v2 with `up --wait`, and
[just](https://just.systems/man/en/settings.html) 1.54 or newer.
Run these commands in the template directory on a trusted laptop.
The launcher makes `./workspace` world-writable and publishes the service
on loopback without a login by default. Other containers may have access.

```bash
just start
just health
```

Expect `workspace healthy`. Open <http://localhost:8080>, choose
**Code Server** and save a file under `/workspace`. It appears in
`./workspace`. The default base includes the `platform` tools.

## Customize and ship

1. [Pin the base](docs/configuration.md#pin-the-base-image) and set the
   destination image repository. The default destination is a placeholder.
2. [Configure certificates, proxies, Git and registries](docs/configuration.md#ca-certificates).
   Add tools and services in [`rootfs/`](rootfs/README.md).
3. [Supply credentials at runtime](docs/configuration.md#workspace-authentication).
   Keep tokens, keys and private endpoints out of shared examples.
4. Run `just up` to rebuild and start. Review [what goes into the image](docs/architecture.md)
   and [platform requirements](docs/configuration.md#platform-requirements)
   before deploying.

## Commands

Run `just` for the full list. Use Bake through `just` to build.
Compose only launches the result.

| Goal | Command |
| --- | --- |
| Start a local image, building it only if missing | `just start` |
| Download a published company image, then start it | `just pull` then `just start` |
| Build only, or rebuild and start | `just build` or `just up` |
| Build and push to the configured registry | `just push` |
| Open zsh or run a command as `dev` | `just shell` or `just exec pwd` |
| Check state, follow logs or diagnose problems | `just status`, `just logs` or `just doctor` |
| Stop and keep volumes | `just down` |
| Delete Compose volumes after confirmation | `just reset` |

Both start commands wait up to 120 seconds for health. `just exec`
passes through input and exit status. Reset keeps host project files but
**also deletes any separate agent volume**.
