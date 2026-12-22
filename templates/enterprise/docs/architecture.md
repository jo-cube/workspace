# What goes into the image

The [Dockerfile](../Dockerfile) adds your configuration to a published workspace image. For a deployment, that one build contains everything. The [Compose launcher](../compose.yaml) also mounts some local files over the built ones, so a change that already works on your laptop may still need a build before it reaches others.

| Input | In the built image | With local Compose |
| --- | --- | --- |
| [CA certificates](configuration.md#ca-certificates) | Added to the system trust | A change needs a rebuild |
| [Git defaults](configuration.md#git) | `/etc/gitconfig` | A change needs a rebuild |
| [Proxy](configuration.md#proxy) | `/etc/enterprise/proxy.env` and `/etc/profile.d/enterprise-proxy.sh` | The local file sets the container environment and is mounted over the copy in the image |
| [Registry files](configuration.md#package-registries) | `/etc/enterprise/registry/` | The local files hide the built copies |
| [Tools and services](../rootfs/README.md) | `rootfs/`, copied to `/` | A change needs a rebuild |
| [Application settings and secrets](configuration.md#workspace-authentication) | Not part of the build | `runtime-config/` and `secrets/`, mounted read-only at `/etc/workspace` and `/secrets` |

Everyone who can use the image can read the files installed from `config/`, even if the checkout is private, so credentials don't belong there. Local Compose mounts the whole directory read-only at `/etc/enterprise`, where the files keep the permissions they have on the host.

Defaults that you manage belong in `/etc`. In `/home/dev`, an existing home volume keeps the user's files and hides whatever a later image changes.

## Build in CI

The runner has to be signed in to the destination registry. `REGISTRY` and `TAG` come from the environment of the job. In this example, `CI_TRUST_BUNDLE` is the path of a file with the public CA certificate, and `just` is installed:

```bash
install -m 0644 "$CI_TRUST_BUNDLE" config/ca-certificates/root-ca.crt
just push
```

The build validates the Caddy configuration, so a broken route fails before anything is published. Afterwards, the registry should show the new tag. Secrets for the running container are supplied separately, when you [deploy](configuration.md#platform-requirements).
