# Releasing

Pushing a version tag is the only way to publish images. The release workflow
builds, tests, signs, and publishes the `code`, `platform`, and `full` flavors
for AMD64 and ARM64 to `ghcr.io/jo-cube/workspace`.

## Before a release

CI runs for pull requests only, so open one, as a draft if you like, to test a
branch. It builds and smoke-tests all three flavors on AMD64 and ARM64. A failed
check prints the last lines of its output.

## Publish

| Tag | Commit must be on | Published tags, for each flavor |
|-----|-------------------|---------------------------------|
| `v1.2.3` | `main` | `<flavor>-1.2.3`, `<flavor>-1.2`, `<flavor>-1`, `<flavor>-latest`; `full` also gets `latest` |
| `v1.2.3-rc.1` | `dev` or `main` | `<flavor>-1.2.3-rc.1` |

```bash
git switch main
git pull --ff-only
git tag v1.2.3
git push origin v1.2.3
```

## What the workflow does

1. **Build**, natively on each platform, and push candidates named
   `<flavor>-candidate-<run-id>-<attempt>-<arch>` with an SBOM and build details.
2. **Test** the candidates by digest, in a job that cannot write to the registry
   or the repository: scan `full` with Trivy, then run the whole smoke suite.
3. **Publish**: combine the tested candidates into one multi-platform index per
   flavor, sign its provenance, then point the release tags at it. Nothing is
   rebuilt. Users can [verify the signature](images.md#verify-an-image).

A failed build, scanner error, or failed check stops the release before any
release tag changes. Vulnerability findings do not: read the
`vulnerabilities-amd64` and `vulnerabilities-arm64` files attached to the run.
They list High and Critical findings that have a fix.

## When something fails

- **Rerun failed jobs** reuses what already passed, including the candidates and
  their digests. If the stored digests have expired, rerun all jobs.
- Tags are updated one after another. If publishing stops halfway, rerun it.
- Do not rerun an old stable release: it moves `latest` and the other shared tags
  back. A rebuild can also differ from the original, because SDKMAN, the
  Rust toolchain, and some packages are resolved at build time.
- The workflow uses only `GITHUB_TOKEN`. For a permission error, check the
  repository's access in the settings of the `workspace` package. The package must
  be public: users and the test job pull without a login.

## Old candidates

Candidate tags stay after every run. A published image shares its package version
with its candidate tag, so deleting that version deletes the release. Delete only
versions that have candidate tags and no other tag, from finished runs. Never
bulk-delete untagged versions: released images refer to them.
