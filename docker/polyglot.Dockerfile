# syntax=docker/dockerfile:1.7
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

ARG TARGETARCH

ENV UV_TOOL_DIR=/opt/uv-tools \
    UV_TOOL_BIN_DIR=/opt/uv-tools/bin \
    UV_CACHE_DIR=/cache/uv \
    XDG_DATA_HOME=/home/dev/.local/share \
    XDG_CACHE_HOME=/home/dev/.cache \
    XDG_BIN_HOME=/home/dev/.local/bin \
    GOPATH=/cache/go \
    GRADLE_USER_HOME=/cache/gradle \
    RUSTUP_HOME=/opt/rust/rustup \
    CARGO_HOME=/opt/rust/cargo \
    SDKMAN_DIR=/opt/sdkman \
    FNM_DIR=/opt/fnm

RUN mkdir -p /opt/uv-tools/bin /cache/uv /cache/go /cache/gradle /opt/rust /opt/sdkman /opt/fnm \
    && chown -R dev:dev /opt/uv-tools /cache /opt/rust /opt/sdkman /opt/fnm

RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt/lists,sharing=locked \
    apt-get update && apt-get install -y --no-install-recommends \
      gcc libc6-dev

# Go
ARG GO_VERSION=1.27.5
RUN --mount=type=cache,target=/cache/go-downloads,sharing=locked \
    set -eux; \
    archive="go${GO_VERSION}.linux-${TARGETARCH}.tar.gz"; \
    checksum="$(curl -fsSL 'https://go.dev/dl/?mode=json&include=all' \
      | jq -er --arg filename "$archive" '.[] | .files[] | select(.filename == $filename) | .sha256')"; \
    cd /cache/go-downloads; \
    if ! printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check --status; then \
      curl -fsSL --retry 5 --retry-all-errors --remove-on-error \
        "https://go.dev/dl/${archive}" -o "$archive"; \
      printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check; \
    fi; \
    rm -rf /usr/local/go; \
    tar -C /usr/local -xzf "$archive"

# Python via uv
RUN mkdir -p /opt/uv-python && chown dev:dev /opt/uv-python
USER dev
ENV PATH="/opt/uv-tools/bin:${PATH}" \
    UV_PYTHON_INSTALL_DIR=/opt/uv-python \
    UV_PYTHON_BIN_DIR=/opt/uv-tools/bin
ARG UV_VERSION=0.13.15
RUN --mount=type=cache,target=/cache/uv,sharing=locked,uid=1000,gid=1000 \
    set -eux; \
    . /etc/arch-env; \
    case "$TARGETARCH" in \
      amd64) checksum=0bfe1e1319fcf977189b2cae1e39de6525f9412714a580b5c6d209d03e7dceab ;; \
      arm64) checksum=9c7ffc5ef480251577f6388ef1c09b5d717a61df5b23bdbd03ebf63ee9102767 ;; \
    esac; \
    cd /tmp; \
    archive="uv-${GNU_ARCH}-unknown-linux-gnu.tar.gz"; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o "$archive" "https://github.com/astral-sh/uv/releases/download/${UV_VERSION}/${archive}"; \
    printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check; \
    tar -xz --strip-components=1 -C /opt/uv-tools/bin -f "$archive"; \
    rm "$archive"; \
    uv python install 3.15.3 --default; \
    uv tool install ipython; \
    uv tool install ruff; \
    uv tool install mypy

# JVM via SDKMAN
RUN --mount=type=cache,target=/opt/sdkman/archives,sharing=locked \
    curl -fsSL "https://get.sdkman.io?rcupdate=false" | bash \
    && bash -lc 'source "$SDKMAN_DIR/bin/sdkman-init.sh" \
    && sdk install java 25.0.5.0+8-tem \
    && sdk install kotlin 2.4.21 \
    && sdk install gradle 9.9.0' \
    && rm -rf "$SDKMAN_DIR/tmp"/*

# Rust
ARG RUSTUP_VERSION=1.29.4
RUN set -eux; \
    . /etc/arch-env; \
    case "$TARGETARCH" in \
      amd64) checksum=dd881cd289f588cae10e098b675fe77e2dc66cba7246a2ef2381f33a0f363c13 ;; \
      arm64) checksum=62688ed6e38d7331725d3d7d6029811188350be85d74f07f6edf22929a8a9125 ;; \
    esac; \
    cd /tmp; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o rustup-init "https://static.rust-lang.org/rustup/archive/${RUSTUP_VERSION}/${GNU_ARCH}-unknown-linux-gnu/rustup-init"; \
    printf '%s  rustup-init\n' "$checksum" | sha256sum --check; \
    chmod +x rustup-init; \
    ./rustup-init -y --profile minimal --default-toolchain stable --no-modify-path; \
    rm rustup-init; \
    "$CARGO_HOME/bin/rustup" component add clippy rustfmt

# Node.js via fnm
ARG FNM_VERSION=1.39.0
ARG NODE_VERSION=26.15.0
ARG NPM_VERSION=12.2.2
RUN set -eux; \
    case "$TARGETARCH" in \
      amd64) archive=fnm-linux.zip; checksum=7807664f39d39fc518da1c35ba0181e4b3267603c4b1dedeb4b5fc6ae440a224 ;; \
      arm64) archive=fnm-arm64.zip; checksum=4eaff58b2c5bf30d0934027572dd0b5bbb60d2a1af309230b53662d4b1d45599 ;; \
    esac; \
    cd /tmp; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o "$archive" "https://github.com/Schniz/fnm/releases/download/v${FNM_VERSION}/${archive}"; \
    printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check; \
    unzip -q "$archive" fnm -d /opt/fnm; \
    rm "$archive"; \
    /opt/fnm/fnm install ${NODE_VERSION}; \
    PATH="/opt/fnm/aliases/default/bin:${PATH}" npm install --global --no-audit --no-fund npm@${NPM_VERSION}; \
    rm -rf /home/dev/.npm

ENV PATH="/usr/local/go/bin:${SDKMAN_DIR}/candidates/java/current/bin:${SDKMAN_DIR}/candidates/kotlin/current/bin:${SDKMAN_DIR}/candidates/gradle/current/bin:${CARGO_HOME}/bin:${FNM_DIR}/aliases/default/bin:${FNM_DIR}:${PATH}" \
    JAVA_HOME="${SDKMAN_DIR}/candidates/java/current"

USER root
