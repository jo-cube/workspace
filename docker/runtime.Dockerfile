# syntax=docker/dockerfile:1

ARG BASE_IMAGE

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS mcp-build
COPY build-ca-certs/ /usr/local/share/ca-certificates/
RUN update-ca-certificates
WORKDIR /src
COPY mcp/go.mod mcp/go.sum ./
RUN go mod download
COPY mcp/ ./
ARG TARGETOS TARGETARCH
ARG WORKSPACE_IMAGE_VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X main.imageVersion=${WORKSPACE_IMAGE_VERSION:-dev}" -o /workspace-mcp .

# A library for the agent's programs on older kernels. It must not need a newer libc than the image has.
FROM ubuntu:26.04 AS compat-build
COPY build-ca-certs/ /usr/local/share/ca-certificates/
RUN apt-get update && apt-get install -y --no-install-recommends gcc libc6-dev
COPY mcp/compat/compat.c /
RUN gcc -shared -fPIC -O2 -U_FORTIFY_SOURCE -Wall -Wextra -Werror -s -o /workspace-compat.so /compat.c

FROM ${BASE_IMAGE}

LABEL org.opencontainers.image.title="workspace" \
      org.opencontainers.image.source="https://github.com/jo-cube/workspace" \
      org.opencontainers.image.description="Containerized development workspace images"

ENV STARSHIP_CONFIG=/etc/starship.toml \
    PYTHONDONTWRITEBYTECODE=1

RUN useradd --system --home-dir /var/lib/caddy --shell /usr/sbin/nologin caddy \
    && install -d -o caddy -g caddy -m 0700 /var/lib/caddy

# Runs what a local agent sends over MCP (docs/mcp.md). The UID is fixed because files in /workspace keep it.
# dev joins the group to edit those files.
RUN groupadd -g 1500 agent \
    && useradd -u 1500 -g agent -M -d /workspace/agent/.home -s /bin/bash agent \
    && usermod -aG agent dev
COPY --from=mcp-build --chmod=0755 /workspace-mcp /usr/local/libexec/workspace-mcp
COPY --from=compat-build --chmod=0644 /workspace-compat.so /usr/local/libexec/workspace-compat.so

COPY config/s6/ /etc/s6-overlay/s6-rc.d/
RUN chmod +x /etc/s6-overlay/s6-rc.d/caddy/run \
    /etc/s6-overlay/s6-rc.d/code-server/run \
    /etc/s6-overlay/s6-rc.d/jupyter/run \
    /etc/s6-overlay/s6-rc.d/mcp/run \
    && cd /etc/s6-overlay/user-bundles.d/user/contents.d \
    && touch caddy code-server jupyter mcp

COPY config/cont-init.d/ /etc/cont-init.d/
RUN chmod +x /etc/cont-init.d/*

COPY scripts/decide-access.sh scripts/decide-mcp.sh scripts/doctor.sh scripts/entrypoint.sh scripts/healthcheck.sh /scripts/
RUN chmod +x /scripts/*.sh

# Where the package xdg-utils has the real one, so installing that replaces ours.
COPY --chmod=0755 scripts/xdg-open.sh /usr/bin/xdg-open

# Drop-in directories for downstream images; see docs/architecture.md
RUN mkdir -p /etc/caddy/conf.d /etc/workspace-health.d

# Caddy reads both as its own user, whatever the modes in the checkout.
COPY --chmod=0644 config/Caddyfile /etc/caddy/Caddyfile
COPY --chmod=0644 config/index.html /srv/index.html
COPY --chmod=0644 config/profile.d/workspace.sh /etc/profile.d/workspace.sh
COPY --chmod=0644 config/profile.d/load /etc/workspace-profile
COPY --chmod=0644 config/zsh/zprofile config/zsh/zshrc /etc/zsh/
# /etc/profile also reads bash.bashrc in interactive login shells.
RUN printf '\n%s\n' 'shopt -q login_shell || . /etc/workspace-profile' >> /etc/bash.bashrc
COPY config/starship.toml /etc/starship.toml
COPY --chown=dev:dev config/dotfiles/ /home/dev/

EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=10s --start-period=120s --retries=3 \
    CMD ["/scripts/healthcheck.sh"]
WORKDIR /workspace
ENTRYPOINT ["/scripts/entrypoint.sh"]
