# Files added to the image

This directory mirrors `/`. Its contents, except for this README, are copied into the image, where they belong to root and are executable. The paths below are relative to `rootfs/`.

| To add | Create |
| --- | --- |
| A tool | `usr/local/bin/<name>` |
| An [MCP guide](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#mcp-guides) | `usr/local/share/workspace/help/<name>.md` |
| [Shell settings](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#shell-settings) | `etc/profile.d/50-<name>.sh` |
| A [startup step](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#startup-step) | `etc/cont-init.d/50-<name>` |
| A [service](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#service) | `etc/s6-overlay/s6-rc.d/<name>/` and the empty file `etc/s6-overlay/user-bundles.d/user/contents.d/<name>` |
| A [browser route](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#route) | `etc/caddy/conf.d/<name>.caddy` |
| A [health check](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#health-check) | `etc/workspace-health.d/<name>.sh` |

[Extending the image](https://github.com/jo-cube/workspace/blob/main/docs/architecture.md#extending-the-image) has a complete example. Startup steps, services, routes and health checks need a base image of `2.0.0` or later.

If MCP may be on, a service behind a route should listen on a Unix socket, because the agent could take a TCP port while the service is down. The section on routes shows how.

Only `etc/` and `usr/local/` are meant to be used here. Files and new directories get mode 0755, even from a private checkout, while existing directories keep their permissions. Everyone in the container can therefore read these files, and secrets don't belong here.
