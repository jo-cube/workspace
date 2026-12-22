# What goes into the image

The [Dockerfile](../Dockerfile) starts with a workspace image. Build the
overlay once for deployment. The [Compose launcher](../compose.yaml) also
mounts local files, so a change that works on a laptop may still need
a rebuild before it reaches users.

| Input | In the built image | With local Compose |
| --- | --- | --- |
| [CA certificates](configuration.md#ca-certificates) | Added to system trust | Rebuild to change trust |
| [Git defaults](configuration.md#git) | `/etc/gitconfig` | Rebuild to change system settings |
| [Proxy](configuration.md#proxy) | `/etc/enterprise/proxy.env` and `/etc/profile.d/enterprise-proxy.sh` | Reads the local file for the environment and mounts it over the image copy |
| [Registry files](configuration.md#package-registries) | `/etc/enterprise/registry/` | Local files hide the built copies |
| [Tools and services](../rootfs/README.md) | `rootfs/` copied to `/` | Rebuild after changes |
| [App settings and secrets](configuration.md#workspace-authentication) | Excluded from build | `runtime-config/` and `secrets/` mounted read-only at `/etc/workspace` and `/secrets` |

Everyone in the image can read the installed files from `config/`, even
when the checkout is private. Keep credentials out of it. Local Compose
mounts the whole tree read-only at `/etc/enterprise`. The mounted files
keep their host permissions.

Use `/etc` for managed defaults. An existing home volume keeps the user's
files and hides changes made under `/home/dev` in a later image.

## Build in CI

Have the runner sign in to the destination registry. Set `REGISTRY` and
`TAG` in the job and supply the public CA certificate as a file named
by `CI_TRUST_BUNDLE`. With just installed, the build step can use

```bash
install -m 0644 "$CI_TRUST_BUNDLE" config/ca-certificates/root-ca.crt
just push
```

Check the pushed tag in the registry. The build runs Caddy validation
so a broken route can fail before publication. Supply runtime secrets
separately when [deploying](configuration.md#platform-requirements).
