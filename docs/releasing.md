# Releasing

A version tag starts the [release workflow](../.github/workflows/release-images.yml).
It builds, tests, signs and publishes the flavors `code`, `platform` and `full`
for AMD64 and ARM64, to `ghcr.io/jo-cube/workspace`.

## Before a release

[CI](../.github/workflows/ci.yml) runs for pull requests only, so a branch is
tested by opening one, which can be a draft. CI builds all three flavors on
AMD64 and ARM64 and runs the [smoke suite](../CONTRIBUTING.md#check-a-change) on
them. A check that fails prints the end of its output where there is any.

## Publish

| Tag | Commit must be on | Published tags, for each flavor |
| --- | --- | --- |
| `v1.2.3` | `main` | `<flavor>-1.2.3`, `<flavor>-1.2`, `<flavor>-1`, `<flavor>-latest`. `full` also gets `latest` |
| `v1.2.3-rc.1` | `dev` or `main` | `<flavor>-1.2.3-rc.1` |

These versions only illustrate the format. A release needs a version that hasn't
been used, on the right commit of the right branch. Push only that tag, not all
local ones, and follow **Release Images** in GitHub Actions until the publish job
has finished.

## What the workflow does

1. **Build.** Each platform builds natively and pushes candidates named
   `<flavor>-candidate-<run-id>-<attempt>-<arch>`, with a software bill of
   materials (SBOM) and build details.
2. **Test.** A job that can't write to the registry or the repository pulls the
   candidates by digest. It scans `full` with Trivy and then runs the whole smoke
   suite.
3. **Publish.** The tested candidates are combined into one multi-platform index
   per flavor. The workflow signs the provenance of each index and only then
   points the release tags at it. Nothing is built again, and users can
   [verify the signature](images.md#verify-an-image).

A failed build, an error of the scanner or a failed check stops the release
before any release tag changes. Vulnerabilities that the scanner finds don't stop
it. They are listed in the artifacts `vulnerabilities-amd64` and
`vulnerabilities-arm64` of the run, which contain the High and Critical findings
that have a fix, and should be read for each release.

## When something fails

- **Rerun failed jobs** in GitHub Actions reuses what already passed, including
  the candidates and their digests. If the stored digests have expired, rerun all
  jobs.
- **Publishing can stop halfway,** because the tags are updated one after another.
  Rerunning it completes them.
- **An old stable release must not be rerun.** That would move `latest` and the
  other shared tags back. The images could also differ from the original ones,
  because SDKMAN, the Rust toolchain and some packages are resolved during the
  build.
- **Permission errors** usually concern the `workspace` package, whose settings
  list the repositories that have access. The registry login uses `GITHUB_TOKEN`,
  and signing also needs the workflow's identity and attestation permissions. The
  package has to be public, because users and the test job pull without a login.

## Old candidates

Candidate tags remain after every run. A published image shares its package
version with its candidate tag, so deleting that version would delete the
release. Only versions that carry nothing but candidate tags, from runs that have
finished, can be deleted, and only after a check that nothing refers to them.
Untagged versions must never be deleted in bulk, because released images refer to
them.
