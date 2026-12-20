# Contributing

Choose the smallest change that serves a reader or user. For a private
addition, start with the [enterprise template](templates/enterprise/README.md).
For a vulnerability, [report it privately](SECURITY.md).

## Find the code

| Change | Start here |
| --- | --- |
| Shared tools or a language | [Dockerfiles](docker/) and [Bake targets](docker-bake.hcl) |
| Startup, login decisions and health | [Scripts](scripts/) and [service definitions](config/s6/) |
| Routing, dashboard or shells | [Runtime configuration](config/) |
| Agent tools and access | [MCP server](mcp/) and [security model](docs/mcp.md) |
| Local launcher | [justfile](justfile), [Compose](compose.yaml) and [tests](tests/) |
| Instructions | [User guides](README.md#where-next) and [settings](docs/settings.md) |

Keep managed configuration in the shared [runtime overlay](docker/runtime.Dockerfile).
Put image tools outside persistent home directories. A new flavor should
serve a distinct group and have CI, smoke tests, releases and documentation.
Keep company-specific tools in downstream images and the template generic.
Use read-only runtime mounts for credentials. Keep secrets out of examples,
builds and logs.

## Build

Follow the [launcher prerequisites](docs/local-development.md). Use
`just` or Docker Buildx Bake. Compose only starts the built images.

```bash
just build code
just up code
```

The first command loads the local image. The second builds and starts it.
Use `just build platform` or `just build full` for one larger image,
`just build-all` for all three. See the [image graph](docs/architecture.md#image-graph).
A direct `docker buildx bake code` uses exported variables. Use `just`
to apply [launcher settings](docs/settings.md#image-and-port) from `.env`.

For a local build behind a private certificate authority, put public `.crt`
files in `build-ca-certs/`. They enter the build and the resulting image.
They cannot fix trust on the Docker host or for earlier package downloads.

## Check a change

Start with a test that would catch the regression. The launcher tests need
Python 3, just and the Docker CLI with Compose and Buildx. They work with
the daemon stopped.

```bash
python3 -m unittest discover -s tests -v
```

For the server, use a disposable Linux environment with the directories
and Go setup in [CI](.github/workflows/ci.yml). Run
`(cd mcp && go test ./...)`. Expect `ok`.

With Docker running, choose one smoke check. Look for zero failures.

```bash
./scripts/smoke-test.sh code
./scripts/smoke-test.sh all
./scripts/smoke-test.sh --no-build all
```

The last form needs existing `<flavor>-smoke` images. `IMAGE_REGISTRY`
defaults to `workspace-test`, the prefix before `/workspace`. Even with
`--no-build` the suite builds temporary template and overlay images.

The suite checks the lifecycle once, using `full` when selected. It tests
empty root-owned volumes, reused configuration, health, crash recovery and
shutdown within Docker's default 10-second stop budget. The larger images exercise a mixed Java/Kotlin build and, in
`full`, every notebook kernel. For lifecycle alone after a `code` smoke
build with default settings, run

```bash
bash scripts/test-lifecycle.sh workspace-test/workspace:code-smoke
```

The scripts shorten health polling in test containers. They clean up their
labeled containers and volumes on exit, including HUP, INT and TERM.
Retain reusable images and build cache. Keep long build output quiet on
success and show only the relevant tail on failure.

[CI and releases](docs/releasing.md) cover both supported architectures.
