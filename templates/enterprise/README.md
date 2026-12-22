# Build a company workspace

This template builds a workspace image for your organization on top of a
published one. The result includes your certificates, proxy and Git settings,
the configuration for your package registries, and any tools of your own. People
use it like the original, through a browser and one HTTP port.

To start, copy this directory into a repository of your own, including the hidden
files.

## Try it locally

You need Docker with Buildx and a Compose v2 that supports `up --wait`, and
[just](https://just.systems/man/en/settings.html) 1.54 or newer. The launcher is
meant for a laptop that only you use. It makes `./workspace` writable for
everyone, publishes the port on the loopback interface, and sets no login by
default, so other containers on the machine may have access.

```bash
just start
just health
```

The first start builds the image. When `just health` prints `workspace healthy`,
the dashboard is at <http://localhost:8080>. Files under `/workspace` in the
container are those in `./workspace` on the host. The default base is `platform`
with its languages and tools.

## Customize and ship

1. [Pin the base image](docs/configuration.md#pin-the-base-image) and set the
   repository for the result. The default is a placeholder.
2. Configure [certificates](docs/configuration.md#ca-certificates), the
   [proxy](docs/configuration.md#proxy), [Git](docs/configuration.md#git) and
   [package registries](docs/configuration.md#package-registries). Tools and
   services of your own go into [`rootfs/`](rootfs/README.md).
3. Decide how [credentials](docs/configuration.md#workspace-authentication) reach
   the container at run time. Tokens, keys and private endpoints don't belong in
   examples that you share.
4. Rebuild and start the result with `just up`. Before a deployment, compare
   [what goes into the image](docs/architecture.md) and the
   [platform requirements](docs/configuration.md#platform-requirements).

## Commands

`just` without arguments lists all commands. Builds go through Bake, which `just`
calls with the right settings. Compose only starts the result.

| Goal | Command |
| --- | --- |
| Start the local image, and build it only if it is missing | `just start` |
| Download a published company image and start it | `just pull`, then `just start` |
| Build only, or rebuild and start | `just build` or `just up` |
| Build and push to the configured registry | `just push` |
| Open zsh, or run a command as `dev` | `just shell` or `just exec pwd` |
| See the state, the log or a diagnosis | `just status`, `just logs` or `just doctor` |
| Stop and keep the volumes | `just down` |
| Delete the Compose volumes, after a question | `just reset` |

`just start` and `just up` wait up to 120 seconds for the container to become
healthy. `just exec` passes input and the exit status through. `just reset` keeps
the project files on the host but **also deletes a separate agent volume** if
there is one.
