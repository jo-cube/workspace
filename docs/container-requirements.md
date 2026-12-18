# Container requirements

Docker's defaults meet every requirement on this page. Read it if your platform
restricts containers, as many Kubernetes and OpenShift clusters do.

| Requirement | Settings that break it | What happens |
|-------------|------------------------|--------------|
| Starts as root | Docker `--user`; Kubernetes `runAsUser`; OpenShift's random user IDs | stops with a message |
| Capabilities `SETUID`, `SETGID` | `--cap-drop ALL`; `capabilities.drop: [ALL]` | stops with a message |
| Capability `CHOWN` | the same | code-server cannot start on a new, empty `/home/dev` volume that belongs to root |
| Capability `KILL` | the same | the container ignores a normal stop until the platform kills it |
| Its own process 1 | `--init`; `shareProcessNamespace: true` | stops with a message |
| Writable `/run` that allows programs to run | `--read-only`; `readOnlyRootFilesystem: true` | stops with a message if `/run` is read-only |
| The image's `ENTRYPOINT` | `--entrypoint`; Kubernetes `command:` | nothing checks or protects the start, [see below](#what-the-container-cannot-detect) |

Root is needed only to start and check the services and to correct the owner of
new volumes. The services run as [other users](architecture.md#users). Started as
one ordinary user, Caddy, the editor, and the file with the credentials would
share that user, so the image refuses instead of dropping the separation.

[MCP](mcp.md), if you switch it on, also needs a kernel with Landlock.

**Not required:** privileged mode, other capabilities, and privilege escalation.
With `no-new-privileges` (`allowPrivilegeEscalation: false`) the workspace works,
but `dev` has no `sudo`. With only the four capabilities above, `sudo` works but
root can do less: it cannot read files that their permissions keep from it. A
`config.env` that root may not read is ignored, so make it readable by root.

## Kubernetes

This is the part of a pod that matters here:

```yaml
spec:
  securityContext:
    fsGroup: 1000                       # lets dev write to new volumes
  containers:
    - name: workspace
      image: ghcr.io/jo-cube/workspace:code-latest
      # No command: here. It would replace the image's ENTRYPOINT.
      securityContext:
        runAsUser: 0
        runAsNonRoot: false
        allowPrivilegeEscalation: false # optional: switches off sudo
        capabilities:
          drop: [ALL]
          add: [SETUID, SETGID, CHOWN, KILL]
```

- The container corrects the owner of `/home/dev` and `/cache`, but not of
  `/workspace`. `dev` (user and group 1000) must be able to write there;
  `fsGroup` does that for most volume types.
- The Pod Security level `baseline` allows these settings; `restricted` does not,
  because it forbids root.
- With `runAsNonRoot: true` and no `runAsUser`, Kubernetes does not start the
  container at all. The reason is in the pod's events, not in the log.

The capabilities, users, and volume owners were tested with Docker's equivalent
settings. Nothing on this page was tested on a Kubernetes or OpenShift cluster.

## Read-only root file system

It works if these directories are writable mounts:

| Directory | Mount |
|-----------|-------|
| `/run` | temporary, and not `noexec`: `--tmpfs /run:exec` with Docker |
| `/tmp` | temporary |
| `/home/dev`, `/cache`, `/workspace` | the usual volumes |

Caddy then logs an error about `/var/lib/caddy`, which is harmless.
With a `noexec` `/run`, the container stops with
`/run/s6/basedir/bin/init: Permission denied`.

## What the container cannot detect

- **A replaced `ENTRYPOINT`.** Kubernetes `command:` and Docker `--entrypoint`
  skip these checks and the [startup rule](architecture.md#startup-rule), which
  keeps port 8080 closed without a login. Use Kubernetes `args:` (Docker's
  command) to run something beside the services.
- **A container with a command** starts even if root cannot switch users, because
  a one-off command such as `docker run --rm --user dev <image> <command>` does
  not need the services. If the browser gets no answer from such a container,
  look for `unable to set supplementary group list` in its log.
