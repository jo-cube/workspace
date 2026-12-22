# Contributing

Small changes with one clear purpose are the easiest to review. An addition that
only your organization needs usually fits better in an image of your own, for
which the [enterprise template](templates/enterprise/README.md) is a starting
point. Please [report vulnerabilities privately](SECURITY.md).

## Find the code

| Change | Start here |
| --- | --- |
| Shared tools or a language | [Dockerfiles](docker/) and [Bake targets](docker-bake.hcl) |
| Startup, login decisions and health | [Scripts](scripts/) and [service definitions](config/s6/) |
| Routing, dashboard or shells | [Runtime configuration](config/) |
| Agent tools and access | [MCP server](mcp/) and [security model](docs/mcp.md) |
| Local launcher | [justfile](justfile), [Compose](compose.yaml) and [tests](tests/) |
| Instructions | [User guides](README.md#documentation) and [settings](docs/settings.md) |

A few conventions keep the images consistent:

- Managed configuration belongs in the shared [runtime overlay](docker/runtime.Dockerfile),
  so that all three images get it.
- Tools are installed outside the home directory. Users keep that directory in
  a volume, which would hide anything a later image adds there.
- Another image flavor is worthwhile if it serves a distinct group of users. It
  also needs CI, smoke tests, releases and documentation of its own.
- Tools of a particular company belong in downstream images, and the template
  stays generic.
- Credentials reach a container through read-only mounts at run time. Examples,
  builds and logs contain none.

## Build

Images are built with Docker Buildx Bake, either directly or through `just`.
Compose only starts what has been built. The [prerequisites](docs/local-development.md)
are those of the launcher.

```bash
just build code
just up code
```

`just build` leaves the image in the local Docker engine, and `just up` builds
it and then starts it. Both accept `platform` and `full` as well, and
`just build-all` builds all three. The [image graph](docs/architecture.md#image-graph)
shows how they depend on each other.

`just` also applies the [launcher settings](docs/settings.md#image-and-port)
from `.env`. A direct `docker buildx bake code` sees only exported variables.

Behind a private certificate authority, public `.crt` files in `build-ca-certs/`
make the build trust it. They also become part of the resulting image. They
have no effect on the Docker host, which pulls the base images, or on the
packages that are installed before the certificates are copied.

## Check a change

Ideally a change starts with a test that fails without it. The launcher tests
need Python 3, just, and the Docker CLI with Compose and Buildx, but no running
Docker daemon.

```bash
python3 -m unittest discover -s tests -v
```

The tests of the MCP server run with `(cd mcp && go test ./...)`. They need
Linux and a few directories in fixed places, so a disposable environment is
best. The [CI workflow](.github/workflows/ci.yml) shows the setup.

The smoke suite builds the images and tests them in containers:

```bash
./scripts/smoke-test.sh code
./scripts/smoke-test.sh all
./scripts/smoke-test.sh --no-build all
```

`--no-build` tests existing images named `<registry>/workspace:<flavor>-smoke`,
where the registry comes from `IMAGE_REGISTRY` and defaults to
`workspace-test`. Even then, the suite builds temporary images for the
enterprise template and an overlay.

The suite covers the container lifecycle once, on `full` if it is among the
selected images. That includes empty volumes owned by root, reused
configuration, health, recovery from a crash, and shutdown within Docker's
default limit of 10 seconds. The larger images also run a mixed Java and Kotlin
build, and `full` runs every notebook kernel. After a smoke build of `code`,
the lifecycle can be tested alone:

```bash
bash scripts/test-lifecycle.sh workspace-test/workspace:code-smoke
```

Test containers check their health more often than usual, to save time. The
scripts remove their labeled containers and volumes when they end, also after
HUP, INT or TERM, and leave the images and the build cache for the next run.
New checks should be quiet when they pass and print only the relevant end of
the output when they fail.

[Releasing](docs/releasing.md) describes how CI and releases cover both
architectures.
