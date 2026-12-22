# Coder integration

This example runs Workspace on a self-hosted [Coder](https://coder.com) server
with a Docker provisioner. The owner of a workspace gets one browser
application for the dashboard, the editor and JupyterLab. Coder's own agent
runs as `dev` beside the [supervised services](architecture.md#services). No
port is published on the host, and the container needs neither privileged mode
nor access to the Docker socket.

The example hasn't been run on a Coder server yet, so try it with a disposable
workspace before you offer it to others.

## Before you start

- **A wildcard access URL.** The browser application uses a subdomain of its
  own. The Coder server needs a setting such as
  `CODER_WILDCARD_ACCESS_URL=*.coder.example.com`, with
  [matching DNS and TLS](https://coder.com/docs/admin/networking/wildcard-access-url).
- **No path-based applications.** Once the wildcard works, set
  `CODER_DISABLE_PATH_APPS=true`. A path-based application shares its origin with
  the Coder API, so a script in any page it shows, such as the output of a
  notebook, could act as you in all your workspaces. Coder
  [recommends this too](https://coder.com/docs/admin/security/security-best-practices).
- **Enough Docker networks.** The example creates one network for each running
  workspace. If Docker runs out of subnets, smaller ranges in
  [`default-address-pools`](https://docs.docker.com/reference/cli/dockerd/) on
  the host help.

## Coder template example

This is a minimal Terraform template. It needs an image of version `2.0.0` or
later, because `PASSWORD` doesn't protect JupyterLab in older ones. The
provisioner needs access to Docker and to `ghcr.io`.

Terraform looks up the digest of `full-2` whenever it refreshes, and pulls the
image again if the digest has changed. The Terraform state contains the
password and the token of the Coder agent, so it has to stay private.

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

# Both applications use this password for the life of the workspace.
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

  # Keep the entrypoint. It starts all services,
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

Without JupyterLab, `platform-2` or `code-2` in place of `full-2` gives a
smaller workspace.

## Access

### Browser

**Workspace** on the workspace page in Coder opens the dashboard, with
code-server at `/code/` and JupyterLab at `/lab`. Both ask for the password,
which the same page shows under `password`. Everyone who may view the workspace
in Coder can read it there.

Keep the password even though Coder has its own login. Coder doesn't protect
connections from inside the Docker network. Without a login, Caddy would listen
only on the container's loopback interface, as the
[startup rule](architecture.md#startup-rule) describes.

### Optional CLI access

The Coder CLI offers a terminal with `coder ssh <workspace>`. It can also
forward the port, which works without a wildcard URL:

```bash
coder port-forward "$CODER_WORKSPACE" --tcp 8080:8080
```

Here, `CODER_WORKSPACE` holds the name of the workspace. While the command runs,
the dashboard is at <http://localhost:8080>.

## Licensing

This repository neither distributes nor modifies Coder. It only documents how
to use these images from a Coder template. [Coder](https://github.com/coder/coder)
includes code under AGPL-3.0, and some of its features need a paid licence.
[Coder's licensing documentation](https://coder.com/docs/admin/licensing)
describes the current terms, which should be compared with the requirements of
your organization before a deployment.
