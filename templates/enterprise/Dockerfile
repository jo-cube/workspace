# Enterprise workspace overlay
# Builds FROM the generic workspace image and adds enterprise-specific config.

# The only default for the base image; docs/configuration.md shows how to pin it.
ARG BASE_IMAGE=ghcr.io/jo-cube/workspace:platform-latest
FROM ${BASE_IMAGE}

RUN test -r /etc/workspace-profile || { \
      echo >&2 'This template needs a workspace base with shell profile support. Update BASE_IMAGE or use the v2.1.0 template.'; \
      exit 1; \
    }

# Enterprise CA certificates
COPY config/ca-certificates/ /usr/local/share/ca-certificates/enterprise/
RUN chmod -R u=rwX,go=rX /usr/local/share/ca-certificates/enterprise \
    && update-ca-certificates

# Compose mounts config/ over /etc/enterprise at runtime.
COPY config/proxy.env /etc/enterprise/proxy.env
RUN chmod 0644 /etc/enterprise/proxy.env \
    && printf '%s\n' \
      '[ -r /etc/enterprise/proxy.env ] || return 0' \
      'set -a' \
      '. /etc/enterprise/proxy.env' \
      'set +a' \
      > /etc/profile.d/enterprise-proxy.sh

# Git enterprise defaults
COPY config/git/gitconfig /etc/gitconfig

# Enterprise package registry configuration (npm, pip, maven, etc.)
COPY config/registry/ /etc/enterprise/registry/
RUN chmod -R u=rwX,go=rX /etc/gitconfig /etc/enterprise/registry

# Tools, startup steps, services, routes, and health checks; see rootfs/README.md.
# Set modes in staging. cp creates readable directories but leaves existing directory modes alone.
COPY rootfs/ /tmp/enterprise-rootfs/
RUN chmod -R 0755 /tmp/enterprise-rootfs \
    && cp -R --remove-destination /tmp/enterprise-rootfs/. / \
    && rm -r /tmp/enterprise-rootfs
RUN caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
