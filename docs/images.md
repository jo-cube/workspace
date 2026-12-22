# Choose an image

The three [images](../README.md#images) build on each other, so the choice
depends on how much you want to have at hand. The [tool list](tools.md) names
the programs in each of them.

## Which tag?

Images are published as `ghcr.io/jo-cube/workspace:<flavor>-<tag>`, where the
flavor is `code`, `platform` or `full`.

| Tag | Follows |
| --- | --- |
| `code-latest` | The newest stable release |
| `code-2` | The newest stable 2.x release |
| `code-2.1` | The newest stable 2.1.x release |
| `code-2.1.0` | One release |
| `code-2.2.0-rc.1` | One pre-release. Pre-releases never move the tags above |

Image tags leave out the `v` of the Git tag. The bare tag `latest` stands for
`full-latest`.

The guides describe the state of the branch you are reading, which can be ahead
of the newest stable release. If an image lacks something that is described
here, a matching pre-release may have it, or you can
[build the checkout](../CONTRIBUTING.md#build). The MCP server, for example, is
included from 2.1.0 on. A running container tells its version through a label:

```bash
docker inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' my-workspace
```

A local build normally reports `dev`. [Upgrading](upgrading.md) lists what
changes between versions, also for older configurations.

## Verify an image

Since v2.0.0, the release workflow signs a record of how each image was built.
With the [GitHub CLI](https://cli.github.com), signed in, you can check that an
image really comes from that workflow. This example checks the default base of
the enterprise template:

```bash
gh attestation verify oci://ghcr.io/jo-cube/workspace:platform-latest \
  --repo jo-cube/workspace \
  --signer-workflow jo-cube/workspace/.github/workflows/release-images.yml
```

A successful check prints the digest, `sha256:…`. An image that fails it should
not be used.

Any tag can be moved later, even one with a full version. To run exactly what
you verified, refer to the image by its digest, as
`ghcr.io/jo-cube/workspace@sha256:…`. [Releasing](releasing.md) describes how
images are built, tested and signed.
