# Container requirements

This page is for running Workspace on a server or a container platform. It
describes what the container needs from its surroundings and what happens if
something is missing.

## One HTTP port

Each workspace is one container that speaks HTTP on **port 8080**. A proxy in
front of it provides HTTPS and passes the root of a dedicated host name to that
port. People need nothing but a browser, because the terminal is part of the
editor. SSH, a second container or another public port isn't required.

- **Storage.** `/workspace`, `/home/dev` and `/cache` need persistent storage,
  and the user `dev` has to be able to write to `/workspace`.
- **Login.** Give each workspace its own [password](settings.md#browser-logins)
  from a secret store. The login doesn't encrypt anything, so the connection
  between the proxy and the container should stay on a private network.
- **Proxy.** It has to support WebSockets and keep the `Host` header, including
  a nonstandard port, as well as the [paths](architecture.md#routes). It should
  set `X-Forwarded-Proto: https` itself and replace any value that a client
  sends. Caddy uses the last value in that header, and the applications rely on
  it to mark their login cookies as secure.
- **Probes.** `/health` shows that Caddy is running, and `/code/healthz` that
  the editor is ready. The image's own [Docker health check](architecture.md#services)
  also covers the optional services.

### With MCP

[Agents](mcp.md) use the paths `/mcp` and `/mcp/file`. The server checks a
bearer token or a transfer key there, so the proxy has to pass on
`Authorization` for **both** paths and must not ask for a browser login on
them. If your proxy exempts these paths from its own login, make sure that no
unprotected route answers there while MCP is off.

A tool call waits up to 50 seconds by default, so the proxy should allow at
least a minute for it, and longer for [large transfers](mcp-tools.md#move-files).
If it has a fixed limit of 30 seconds,
[`MCP_MAX_WAIT_SECONDS=20`](settings.md#mcp-access) leaves room for the start of
a command and the delivery of the reply. This shortens only how long `run` and
`output` wait, while the job itself continues. A client that was cut off may not
have received the job ID, so it should look at the list of jobs before it
repeats a command.

Limits on the size of a request body apply to uploads as well. The agent has the
network access of the container, which you may want to restrict.

## Startup requirements

Docker's default user and capabilities are sufficient. On platforms that restrict
containers further, such as Kubernetes and OpenShift, the following requirements
are worth checking.

| Requirement | Settings that break it | What happens |
| --- | --- | --- |
| Start as root | A non-root `--user` or `runAsUser`, OpenShift's random user IDs | Stops with a message |
| Capabilities `SETUID` and `SETGID` | `--cap-drop ALL`, `capabilities.drop: [ALL]` | Stops with a message |
| Capability `CHOWN` | The same | code-server can fail on a new home volume that root owns. JupyterLab also needs it for its socket directory |
| Capability `KILL` | The same | The container ignores a normal stop until the platform kills it |
| Its own process 1 | `--init`, `shareProcessNamespace: true` | Stops with a message |
| A writable `/run` that allows programs to run | `--read-only`, `readOnlyRootFilesystem: true` | Stops with a message if `/run` is read-only |
| The image's `ENTRYPOINT` | `--entrypoint`, Kubernetes `command:` | Nothing checks or protects the start, [see below](#what-the-container-cannot-detect) |

Root starts and checks the services and corrects the owner of new volumes,
while the services themselves run as [other users](architecture.md#users). If
everything started as one ordinary user, Caddy, the editor and the file with
the credentials would share that user. A normal start therefore refuses such a
setup.

Privileged mode and privilege escalation aren't needed. They only matter for
`sudo`:

- With `no-new-privileges`, or `allowPrivilegeEscalation: false`, the workspace
  works, but `dev` has no `sudo`.
- With escalation allowed and only the four capabilities above, `sudo` works
  with fewer privileges. Root then can't read files whose permissions exclude
  it, so the [configuration file](settings.md#where-to-set-values) has to be
  readable for root. If it isn't, a file at the default path is ignored, and a
  path that you set stops startup.

MCP has [requirements for the kernel](mcp.md#what-it-cannot-reach) as well.

## Kubernetes

This part of a pod specification expects a Secret named `workspace-login` with
the key `password`. The persistent mounts depend on your storage and are left
out.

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
  `/workspace`. There, `dev` (user and group 1000) needs write access, which
  `fsGroup` provides for most types of volumes.
- The [Pod Security](https://kubernetes.io/docs/concepts/security/pod-security-standards/)
  level `baseline` allows these settings. The level `restricted` forbids root.
- With `runAsNonRoot: true` and no `runAsUser`, Kubernetes doesn't start the
  container at all. The reason is then in the events of the pod, not in the log.

The settings for users and volumes were tested with their equivalents in
Docker. The example itself hasn't been tested on a Kubernetes or OpenShift
cluster.

## Read-only root file system

The container can run with a read-only root file system if these directories
are writable mounts:

| Directory | Mount |
| --- | --- |
| `/run` | Temporary, and programs must be allowed to run. With Docker, `--tmpfs /run:exec` |
| `/tmp` | Temporary |
| `/home/dev`, `/cache`, `/workspace` | The usual volumes |

If `/run` is mounted with `noexec`, the container stops with
`/run/s6/basedir/bin/init: Permission denied`. An error from Caddy about
`/var/lib/caddy` is harmless in this setup.

## What the container cannot detect

**A replaced `ENTRYPOINT`.** Kubernetes `command:` and Docker `--entrypoint`
skip the checks above and also the [startup rule](architecture.md#startup-rule),
which decides whether port 8080 can be reached. To run something beside the
services, use Kubernetes `args:`, which is Docker's command. It starts as root,
so it should drop privileges itself.

**Missing capabilities for a container with a command.** Startup doesn't check
whether root can switch users in this case, because a one-off command may do its
work without the services. If the browser gets no answer from such a container,
`unable to set supplementary group list` in its log points to this cause.
