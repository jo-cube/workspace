# Files added to the image

This directory mirrors `/`. Everything here except this README is copied into the
image, owned by root and executable. Use these paths relative to `rootfs/`.

| To add | Create |
|--------|--------|
| A tool | `usr/local/bin/<name>` |
| An [MCP guide](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#mcp-guides) | `usr/local/share/workspace/help/<name>.md` |
| [Shell settings](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#shell-settings) | `etc/profile.d/50-<name>.sh` |
| A startup step | `etc/cont-init.d/50-<name>` |
| A service | `etc/s6-overlay/s6-rc.d/<name>/` and the empty file `etc/s6-overlay/user-bundles.d/user/contents.d/<name>` |
| A browser route | `etc/caddy/conf.d/<name>.caddy` |
| A health check | `etc/workspace-health.d/<name>.sh` |

[Extending the image](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#extending-the-image)
explains each hook, with a complete example. Startup steps, services, routes, and
health checks need a base image of `2.0.0` or later.

If MCP may be on, let a service behind a route listen on a Unix socket. The
agent can take the port while the service is down.
[Route](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#route) shows how.

Use only `etc/` and `usr/local/`. Files and new directories get mode 0755 even
from a private checkout. Existing directories keep their permissions. Never
put secrets here.
