ARG BASE_IMAGE
FROM ${BASE_IMAGE}

COPY --chmod=0755 etc/ /etc/
RUN caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
