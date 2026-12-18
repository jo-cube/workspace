# Coder integration

This image family works with self-hosted [Coder](https://coder.com) instances as workspace images.

## How it works

Coder provisions containers from workspace templates. These images provide:
- code-server as the browser IDE (Coder's built-in web terminal also works)
- A single proxy port (8080) for all web services
- SSH access via `coder ssh`

The Coder agent runs as `dev`; s6 remains PID 1 and continues to supervise
Caddy, code-server, and JupyterLab. The example below does not publish a host
port or require privileged mode.

## Before you start

- **Set a wildcard access URL** on the Coder server, for example
  `CODER_WILDCARD_ACCESS_URL=*.coder.example.com`, with
  [matching DNS and TLS](https://coder.com/docs/admin/networking/wildcard-access-url).
  The example serves the workspace on its own subdomain and does not open without it.
- **Then set `CODER_DISABLE_PATH_APPS=true`.** A path-based app shares an origin with
  the Coder API, so a script in any page it shows, such as a notebook output, can act
  as you in all your workspaces. Coder
  [recommends this too](https://coder.com/docs/admin/security/security-best-practices).
- **Check the number of networks.** The example creates one Docker network per running
  workspace. Docker's default address ranges allow about 30 per host; for more, set
  smaller ranges in
  [`default-address-pools`](https://docs.docker.com/reference/cli/dockerd/) on the host.

## Coder template example

Minimal Terraform template for a Docker-based Coder workspace. It needs an image of
`2.0.0` or later: in older ones, `PASSWORD` does not protect JupyterLab.

The example was checked against the documentation of Coder and the Terraform
providers, but it has not been run on a Coder server. Please report what you find
when you use it.

At every start and stop of a workspace, the example asks the registry for the current
`full-2` and downloads it when it has changed, so later 2.x releases and their
security fixes arrive. The Coder provisioner therefore needs to reach `ghcr.io`.

```hcl
terraform {
  required_providers {
    coder = {
      source  = "coder/coder"
      version = "~> 2.0"
    }
    docker = {
      source  = "kreuzwerker/docker"
      version = "~> 3.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.0"
    }
  }
}

data "coder_provisioner" "me" {}
data "coder_workspace" "me" {}
data "coder_workspace_owner" "me" {}

resource "coder_agent" "main" {
  os   = "linux"
  arch = data.coder_provisioner.me.arch
  dir  = "/workspace"
}

# Protects code-server and JupyterLab; stays the same for the life of the workspace.
resource "random_password" "workspace" {
  length  = 24
  special = false
}

data "docker_registry_image" "workspace" {
  name = "ghcr.io/jo-cube/workspace:full-2"
}

# Downloads the image again when the tag points to a new release.
resource "docker_image" "workspace" {
  name          = data.docker_registry_image.workspace.name
  pull_triggers = [data.docker_registry_image.workspace.sha256_digest]
  keep_locally  = true
}

# Containers on Docker's default network can reach each other, so each workspace gets its own.
resource "docker_network" "workspace" {
  count = data.coder_workspace.me.start_count
  name  = "coder-${data.coder_workspace.me.id}"
}

resource "docker_volume" "home" {
  name = "coder-${data.coder_workspace.me.id}-home"
}

resource "docker_volume" "workspace" {
  name = "coder-${data.coder_workspace.me.id}-workspace"
}

resource "docker_volume" "cache" {
  name = "coder-${data.coder_workspace.me.id}-cache"
}

resource "docker_container" "workspace" {
  count = data.coder_workspace.me.start_count

  name     = "coder-${data.coder_workspace_owner.me.name}-${lower(data.coder_workspace.me.name)}"
  image    = docker_image.workspace.image_id
  hostname = data.coder_workspace.me.name

  # Set the command, not the entrypoint: the image's entrypoint starts all services,
  # runs this command beside them, and stops the container when the Coder agent exits.
  command = [
    "/command/s6-setuidgid",
    "dev",
    "/usr/bin/env",
    "HOME=/home/dev",
    "USER=dev",
    "/bin/sh",
    "-c",
    replace(coder_agent.main.init_script, "/localhost|127\\.0\\.0\\.1/", "host.docker.internal"),
  ]

  env = [
    "CODER_AGENT_TOKEN=${coder_agent.main.token}",
    "PASSWORD=${random_password.workspace.result}",
  ]

  networks_advanced {
    name = docker_network.workspace[0].name
  }

  host {
    host = "host.docker.internal"
    ip   = "host-gateway"
  }

  volumes {
    container_path = "/workspace"
    volume_name    = docker_volume.workspace.name
  }

  volumes {
    container_path = "/home/dev"
    volume_name    = docker_volume.home.name
  }

  volumes {
    container_path = "/cache"
    volume_name    = docker_volume.cache.name
  }
}

# Shows the password on the workspace page in Coder, hidden until you reveal it.
resource "coder_metadata" "workspace" {
  count       = data.coder_workspace.me.start_count
  resource_id = docker_container.workspace[0].id

  item {
    key       = "password"
    value     = random_password.workspace.result
    sensitive = true
  }
}

resource "coder_app" "workspace" {
  agent_id     = coder_agent.main.id
  slug         = "workspace"
  display_name = "Workspace"
  url          = "http://localhost:8080"
  subdomain    = true
  share        = "owner"
  open_in      = "tab"

  healthcheck {
    url       = "http://localhost:8080/code/healthz"
    interval  = 10
    threshold = 3
  }
}
```

The Coder provisioner needs its normal access to the target Docker daemon. The
workspace container itself does not need the Docker socket, privileged mode, or
extra Linux capabilities.

`full` includes JupyterLab. For a smaller workspace without it, use
`platform-2` or `code-2`.

## Access

### Browser

Open **Workspace** on the workspace page in Coder. It shows the dashboard, with
code-server at `/code/` and JupyterLab at `/lab`. Both ask for the password, which is
on the same page under `password`; everyone who may view the workspace in Coder can
read it there.

Keep the password, although Coder asks for a login as well. Coder's login does not
protect the port inside the Docker host, and without a credential JupyterLab refuses
Coder's host name. The [startup rule](architecture.md#startup-rule) has the details.

### Terminal

```bash
coder ssh <workspace-name>
```

### Port forwarding

This works without a wildcard access URL:

```bash
coder port-forward <workspace-name> --tcp 8080:8080
```

Then open `http://localhost:8080`.

## Licensing

This repository does not distribute or modify Coder. It only documents how to
use these images from a Coder template. Coder Community is self-hosted and
licensed under AGPLv3; some enterprise features require a Premium license. Check
[Coder's current licensing documentation](https://coder.com/docs/admin/licensing)
against your organization's requirements before deployment.
