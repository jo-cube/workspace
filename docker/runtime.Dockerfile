# syntax=docker/dockerfile:1

ARG BASE_IMAGE

FROM ${BASE_IMAGE}

LABEL org.opencontainers.image.title="workspace" \
      org.opencontainers.image.source="https://github.com/jo-cube/workspace" \
      org.opencontainers.image.description="Containerized development workspace images"

ENV STARSHIP_CONFIG=/etc/starship.toml \
    PYTHONDONTWRITEBYTECODE=1

RUN useradd --system --home-dir /var/lib/caddy --shell /usr/sbin/nologin caddy \
    && install -d -o caddy -g caddy -m 0700 /var/lib/caddy

COPY config/s6/ /etc/s6-overlay/s6-rc.d/
RUN chmod +x /etc/s6-overlay/s6-rc.d/caddy/run \
    /etc/s6-overlay/s6-rc.d/code-server/run \
    /etc/s6-overlay/s6-rc.d/jupyter/run \
    && cd /etc/s6-overlay/user-bundles.d/user/contents.d \
    && touch caddy code-server jupyter

COPY config/cont-init.d/ /etc/cont-init.d/
RUN chmod +x /etc/cont-init.d/*

COPY scripts/decide-access.sh scripts/doctor.sh scripts/entrypoint.sh scripts/healthcheck.sh /scripts/
RUN chmod +x /scripts/*.sh

# Drop-in directories for downstream images; see docs/architecture.md
RUN mkdir -p /etc/caddy/conf.d /etc/workspace-health.d

# Caddy reads both as its own user, whatever the modes in the checkout.
COPY --chmod=0644 config/Caddyfile /etc/caddy/Caddyfile
COPY --chmod=0644 config/index.html /srv/index.html
COPY config/profile.d/workspace.sh /etc/profile.d/workspace.sh
COPY config/starship.toml /etc/starship.toml
COPY config/zsh/zshrc /etc/zsh/zshrc
COPY --chown=dev:dev config/dotfiles/ /home/dev/

EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=10s --start-period=120s --retries=3 \
    CMD ["/scripts/healthcheck.sh"]
WORKDIR /workspace
ENTRYPOINT ["/scripts/entrypoint.sh"]
