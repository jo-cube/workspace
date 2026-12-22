# Container requirements

## One HTTP port

Run one container per workspace. Keep its entrypoint and route the root
of a dedicated HTTPS host to **HTTP port 8080**. Users need only a browser.
The editor terminal runs inside the workspace. No SSH, second service
container or additional public port is required.

1. Choose an [image](images.md). Mount persistent storage for `/workspace`,
   `/home/dev` and `/cache`. Make `/workspace` writable by `dev`.
2. Supply a unique [browser password](settings.md#browser-logins) from a
   secret store. Keep the backend private. The login doesn't encrypt traffic.
3. At the HTTPS proxy, preserve `Host` (including a nonstandard port),
   support WebSockets and set `X-Forwarded-Proto: https`. Replace untrusted
   client values. Caddy checks the final scheme and the applications use it
   for secure login cookies. Preserve [route paths](architecture.md#routes).
4. Visit `/`, choose **Code Server** and sign in. Use `/health` for proxy
   liveness and `/code/healthz` for editor readiness. Docker's
   [full probe](architecture.md#services) also checks optional services.

For [MCP](mcp.md), pass `Authorization` through on **both** `/mcp` and
`/mcp/file`. Don't challenge those paths with a browser login. The server
checks a bearer token or transfer key itself. Allow at least a minute for
tool requests and longer for [large transfers](mcp-tools.md#move-files).
For a fixed 30-second proxy timeout, set
[`MCP_MAX_WAIT_SECONDS=20`](settings.md#mcp-access) to leave room for
startup and delivery of the reply. This shortens waits for `run` and
`output` without shortening the job. A disconnected client can miss
the job ID. Check the job list before repeating a command.
Check body size limits and restrict outbound network access if needed.
Don't expose an unprotected fallback route on those paths when MCP is off.

## Startup requirements

Docker's default user and capabilities suffice. Check these settings on
platforms that restrict containers, including Kubernetes and OpenShift.

| Requirement | Settings that break it | What happens |
|-------------|------------------------|--------------|
| Starts as root | Non-root `--user` or `runAsUser`, OpenShift's random user IDs | stops with a message |
| Capabilities `SETUID`, `SETGID` | `--cap-drop ALL`, `capabilities.drop: [ALL]` | stops with a message |
| Capability `CHOWN` | the same | code-server can fail on a new root-owned home volume. JupyterLab also needs its socket directory reassigned |
| Capability `KILL` | the same | the container ignores a normal stop until the platform kills it |
| Its own process 1 | `--init`, `shareProcessNamespace: true` | stops with a message |
| Writable `/run` that allows programs to run | `--read-only`, `readOnlyRootFilesystem: true` | stops with a message if `/run` is read-only |
| The image's `ENTRYPOINT` | `--entrypoint`, Kubernetes `command:` | nothing checks or protects the start, [see below](#what-the-container-cannot-detect) |

The standard startup uses root to start and check the services and to correct the owner of
new volumes. The services run as [other users](architecture.md#users). Started as
one ordinary user, Caddy, the editor, and the file with the credentials would
share that user, so a normal service start refuses that setup.

For MCP also check the [kernel requirements](mcp.md#what-it-cannot-reach).

The standard services can run without privileged mode or privilege escalation.
With `no-new-privileges` (`allowPrivilegeEscalation: false`) the workspace works,
but `dev` has no `sudo`. With escalation enabled but only the four capabilities above,
`sudo` works with fewer privileges. It cannot read files that their permissions keep from it. Make the
[config file](settings.md#where-to-set-values) readable by root. An unreadable
default file is ignored. An unreadable explicit path stops startup.

## Kubernetes

This pod fragment assumes a Secret named `workspace-login` with a
`password` key. Add persistent mounts for your storage provider.

```yaml
spec:
  securityContext:
    fsGroup: 1000                       # lets dev write to new volumes
  containers:
    - name: workspace
      image: ghcr.io/jo-cube/workspace:code-latest
      env:
        - name: PASSWORD
          valueFrom:
            secretKeyRef:
              name: workspace-login
              key: password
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
  `/workspace`. `dev` (user and group 1000) needs write access there.
  `fsGroup` does that for most volume types.
- The [Pod Security](https://kubernetes.io/docs/concepts/security/pod-security-standards/) level `baseline` allows these settings.
  The `restricted` level forbids root.
- With `runAsNonRoot: true` and no `runAsUser`, Kubernetes does not start the
  container at all. The reason is in the pod's events, not in the log.

The user and volume settings were tested with Docker equivalents. This
example hasn't been tested on a Kubernetes or OpenShift cluster.

## Read-only root file system

Provide writable mounts for the following directories.

| Directory | Mount |
|-----------|-------|
| `/run` | Temporary and executable. With Docker use `--tmpfs /run:exec` |
| `/tmp` | temporary |
| `/home/dev`, `/cache`, `/workspace` | the usual volumes |

Caddy then logs an error about `/var/lib/caddy`, which is harmless.
With a `noexec` `/run`, the container stops with
`/run/s6/basedir/bin/init: Permission denied`.

## What the container cannot detect

- **A replaced `ENTRYPOINT`.** Kubernetes `command:` and Docker `--entrypoint`
  skip these checks and the [startup rule](architecture.md#startup-rule), which
  decides when port 8080 is reachable. Use Kubernetes `args:` (Docker's
  command) to run something beside the services. Drop privileges in your
  command. By default it starts as root.
- **A container with a command** skips the check that root can switch
  users. One-off commands may work even without the services. If the browser gets no answer from such a container,
  look for `unable to set supplementary group list` in its log.
