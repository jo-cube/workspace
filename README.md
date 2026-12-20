# Workspace

Open a browser to edit code, run a terminal and, with `full`, work in
JupyterLab. One Linux container serves everything over HTTP on port 8080.
You can also give a local AI client its own user and folder through the
[Model Context Protocol](https://modelcontextprotocol.io/) (MCP). MCP is off by default.

| Choose | What you get |
| --- | --- |
| `code` | code-server (VS Code in your browser), Git, shells and command-line tools |
| `platform` | `code` plus Python, Java, Kotlin, Gradle, Go, Rust, Node.js, Kubernetes and database clients |
| `full` | `platform` plus JupyterLab, notebook kernels, debuggers and security tools |

All three run on Linux AMD64 and ARM64. See the [tool list](docs/tools.md)
or [choose and verify an image](docs/images.md).

## Try it on your laptop

You need Docker, a shell such as Bash or zsh, and OpenSSL. No checkout is
needed. Start in a private folder **outside any repository**. Create a fresh
directory for the login and keep the password the command prints.

```bash
mkdir -m 700 my-workspace-config &&
  login=$(openssl rand -hex 16) &&
  printf 'PASSWORD=%s\n' "$login" > my-workspace-config/config.env &&
  cat my-workspace-config/config.env
```

Run this from the same place. If port 8080 is busy, change the **first**
8080 in the command and the port in the URL. To try another image, change
`code-latest` to `platform-latest` or `full-latest`.

```bash
docker run -d --name my-workspace -p 127.0.0.1:8080:8080 \
  -v "$PWD/my-workspace-config:/etc/workspace:ro" \
  -v my-projects:/workspace -v my-home:/home/dev -v my-cache:/cache \
  ghcr.io/jo-cube/workspace:code-latest
```

Docker prints a container ID. Once it starts, open <http://127.0.0.1:8080>,
choose **Code Server** and paste the part after `PASSWORD=`. In the editor's
terminal, `pwd` should print `/workspace`. Save a file there. Docker keeps
your projects, home and caches in named volumes.

Use `docker stop my-workspace` and `docker start my-workspace` to come
back later. If the page doesn't open, check `docker logs my-workspace`.
Keep `127.0.0.1` so Docker publishes only on your laptop.

## Where next?

- **Use a local project** with the [checkout and `just`](docs/local-development.md),
  or [upgrade an existing workspace](docs/upgrading.md).
- **Connect an agent** after reading [what is not prevented](docs/mcp.md#what-is-not-prevented).
  Check [the image version](docs/images.md#which-tag), [switch on MCP](docs/mcp.md#switch-it-on-and-off),
  [connect a client](docs/mcp-clients.md) or [move files](docs/mcp-tools.md#move-files).
- **Run a server** with [one HTTP port](docs/container-requirements.md),
  [Kubernetes](docs/container-requirements.md#kubernetes) or [Coder](docs/coder.md).
  Check [settings and logins](docs/settings.md) before exposing the port.
- **Build a company image** from the [enterprise template](templates/enterprise/README.md)
  or [add a service or route](docs/architecture.md#extending-the-image).
- **Work on the project** with the [architecture guide](docs/architecture.md),
  [contributor guide](CONTRIBUTING.md) and [release guide](docs/releasing.md).
  [Report security issues privately](SECURITY.md).

## Licence

This repository is licensed under [Apache-2.0](LICENSE). The images bundle
third-party tools that keep their own licences. For example, [`mc`](https://github.com/pgsty/mc) in
`platform` and `full` is AGPL-3.0.
