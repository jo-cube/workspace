# syntax=docker/dockerfile:1
# code.Dockerfile — base + code-server

ARG BASE_IMAGE
FROM ${BASE_IMAGE}

ARG TARGETARCH

ARG CODE_SERVER_VERSION=4.151.0
RUN set -eux; \
    case "$TARGETARCH" in \
      amd64) checksum=91df6a8166151ff511b353a9e6b55eb07ac510c72f22d1ec2b6283e97a3bdd1a ;; \
      arm64) checksum=c63a93feaf4f902ca3af7a0ce784777d0a0abbcfcf29376a722406696b75b4ef ;; \
    esac; \
    cd /tmp; \
    archive="code-server-${CODE_SERVER_VERSION}-linux-${TARGETARCH}.tar.gz"; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o "$archive" "https://github.com/coder/code-server/releases/download/v${CODE_SERVER_VERSION}/${archive}"; \
    printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check; \
    prefix="/usr/local/lib/code-server-${CODE_SERVER_VERSION}"; \
    mkdir "$prefix"; \
    tar -xz --strip-components=1 -C "$prefix" -f "$archive"; \
    ln -s "$prefix/bin/code-server" /usr/local/bin/code-server; \
    rm "$archive"; \
    code-server --version

ENV ENABLE_CODE=true
