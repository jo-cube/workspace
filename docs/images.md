# Choose an image

Choose a [flavor](../README.md#workspace) by what you need to run.
Check the [tools and compatibility notes](tools.md) for individual programs.
The [Docker example](../README.md#try-it-on-your-laptop) needs no checkout.

## Which tag?

Use `ghcr.io/jo-cube/workspace:<flavor>-<tag>`. For example, `code-latest`
follows stable releases. `platform-2` follows stable 2.x releases. A full
version selects one release. Omit the leading `v` of the Git tag.
The bare `latest` tag selects `full`.

**MCP needs the changes for 2.1.0.** The 2.0.0 images have no MCP server.
Pre-releases have their own tags and never update `latest`. If the stable
image doesn't have a feature on this branch, [build the checkout](../CONTRIBUTING.md#build)
or use a matching release. Check the version of the running example with

```bash
docker inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' my-workspace
```

A local build normally prints `dev`. For upgrades, including what changes for
older configurations, see [Upgrading](upgrading.md).

## Verify an image

From v2.0.0 on, the release workflow signs a record of how each image was
built. With the [GitHub CLI](https://cli.github.com) signed in, check that
the workflow published the image you plan to use. For example, to check the
base of the enterprise template, run

```bash
gh attestation verify oci://ghcr.io/jo-cube/workspace:platform-latest \
  --repo jo-cube/workspace \
  --signer-workflow jo-cube/workspace/.github/workflows/release-images.yml
```

Look for successful verification and a `sha256:…` digest. Stop if verification
fails. Even a version tag can move. To run exactly what you verified, use
`ghcr.io/jo-cube/workspace@sha256:…` with that digest in place of the tagged
image. See [how releases are published](releasing.md).
