# syntax=docker/dockerfile:1
# platform.Dockerfile — polyglot + Kubernetes/cloud/API/DB tooling
# All binary downloads are multi-arch (amd64/arm64).

ARG BASE_IMAGE

FROM pgsty/mc:RELEASE.2026-10-26T00-00-00Z@sha256:ce62c9053c69ce12a527a322345b5ad9f44b5f8a7b8189f82e516f2e3f30f1d8 AS mc-bin

FROM ${BASE_IMAGE}

ARG TARGETARCH

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

# Tool-specific arch mapping (appended to /etc/arch-env from base)
RUN <<EOF
set -eu
case "${TARGETARCH}" in
  amd64) printf 'LAZYGIT_ARCH=x86_64\n' ;;
  arm64) printf 'LAZYGIT_ARCH=arm64\n' ;;
esac >> /etc/arch-env
EOF

# Database clients
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt/lists,sharing=locked \
    apt-get update && apt-get install -y --no-install-recommends \
      postgresql-client redis-tools kcat miller rsync rocksdb-tools \
      datamash pv parallel gawk

# Build Go tools with the image toolchain so standard-library security fixes apply.
ARG GRON_VERSION=0.7.1
ARG S5CMD_VERSION=2.3.0
ARG GRPCURL_VERSION=1.9.4
# grpcurl 1.9.4 requires x/net v0.58.0, affected by GO-2026-6610, GO-2026-7051, and
# GO-2026-7052. Remove this override when a release requires v0.64.0 or newer.
ARG GRPCURL_NET_VERSION=v0.64.0
# Mount all of GOPATH so root creates pkg/mod and pkg/sumdb only in the build cache.
RUN --mount=type=bind,source=docker/retry-download.sh,target=/tmp/retry-download.sh \
    --mount=type=cache,target=/cache/go,sharing=locked \
    --mount=type=cache,target=/home/dev/.cache/go-build,sharing=locked \
    set -eux; \
    source /tmp/retry-download.sh; \
    GOBIN=/usr/local/bin retry_download go install github.com/tomnomnom/gron@v${GRON_VERSION}; \
    GOBIN=/usr/local/bin retry_download go install github.com/peak/s5cmd/v2@v${S5CMD_VERSION}; \
    mkdir /tmp/grpcurl-build; \
    cd /tmp/grpcurl-build; \
    go mod init workspace-grpcurl-build; \
    retry_download go get github.com/fullstorydev/grpcurl/cmd/grpcurl@v${GRPCURL_VERSION}; \
    retry_download go get golang.org/x/net@${GRPCURL_NET_VERSION}; \
    GOBIN=/usr/local/bin retry_download go install -mod=mod github.com/fullstorydev/grpcurl/cmd/grpcurl; \
    rm -rf /tmp/grpcurl-build

# Maintained MinIO client fork; keep the existing command and ~/.mc configuration.
COPY --from=mc-bin /usr/bin/mc /usr/local/bin/mc

# websocat
ARG WEBSOCAT_VERSION=1.14.2
RUN set -eux; \
    source /etc/arch-env; \
    case "$TARGETARCH" in \
      amd64) checksum=cd26f92cb507f620e2d54fe6e126f4dc191f3eee90f2b53bccf07eac0645ec84 ;; \
      arm64) checksum=cdd6b0bee24c81c537cb9ef257b433625355e0bbe002235f8df1e70acbd2c1dd ;; \
    esac; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o /usr/local/bin/websocat \
      "https://github.com/vi/websocat/releases/download/v${WEBSOCAT_VERSION}/websocat.${MUSL_ARCH}"; \
    printf '%s  /usr/local/bin/websocat\n' "$checksum" | sha256sum --check; \
    chmod +x /usr/local/bin/websocat

# kubectl + helm
ARG KUBECTL_VERSION=v1.37.4
ARG HELM_VERSION=v4.3.3
RUN set -eux; \
    cd /tmp; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o kubectl "https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/${TARGETARCH}/kubectl"; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o kubectl.sha256 "https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/${TARGETARCH}/kubectl.sha256"; \
    printf '%s  kubectl\n' "$(cat kubectl.sha256)" | sha256sum --check; \
    install -m 0755 kubectl /usr/local/bin/kubectl; \
    archive="helm-${HELM_VERSION}-linux-${TARGETARCH}.tar.gz"; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o "$archive" "https://get.helm.sh/${archive}"; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o "${archive}.sha256sum" "https://get.helm.sh/${archive}.sha256sum"; \
    sha256sum --check "${archive}.sha256sum"; \
    tar -xzf "$archive"; \
    install -m 0755 "linux-${TARGETARCH}/helm" /usr/local/bin/helm; \
    rm -rf kubectl kubectl.sha256 "$archive" "${archive}.sha256sum" "linux-${TARGETARCH}"

# k9s + stern + kubectx/kubens
ARG K9S_VERSION=v0.51.0
ARG STERN_VERSION=1.35.0
ARG KUBECTX_VERSION=v0.11.0
RUN set -eux; \
    cd /tmp; \
    archive="k9s_Linux_${TARGETARCH}.tar.gz"; \
    curl -fsSLo "$archive" \
      "https://github.com/derailed/k9s/releases/download/${K9S_VERSION}/${archive}"; \
    curl -fsSLo k9s-checksums.sha256 \
      "https://github.com/derailed/k9s/releases/download/${K9S_VERSION}/checksums.sha256"; \
    awk -v archive="$archive" '$2 == archive' k9s-checksums.sha256 | sha256sum --check; \
    tar -xz -C /usr/local/bin -f "$archive" k9s; \
    rm "$archive" k9s-checksums.sha256; \
    archive="stern_${STERN_VERSION}_linux_${TARGETARCH}.tar.gz"; \
    curl -fsSLo "$archive" \
      "https://github.com/stern/stern/releases/download/v${STERN_VERSION}/${archive}"; \
    curl -fsSLo stern-checksums.txt \
      "https://github.com/stern/stern/releases/download/v${STERN_VERSION}/checksums.txt"; \
    awk -v archive="$archive" '$2 == archive' stern-checksums.txt | sha256sum --check; \
    tar -xz -C /usr/local/bin -f "$archive" stern; \
    rm "$archive" stern-checksums.txt; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o /usr/local/bin/kubectx "https://github.com/ahmetb/kubectx/releases/download/${KUBECTX_VERSION}/kubectx"; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o /usr/local/bin/kubens "https://github.com/ahmetb/kubectx/releases/download/${KUBECTX_VERSION}/kubens"; \
    printf '%s  %s\n' \
      1905c04422efe305d5b27f7526c3573a8c00b9e291e825dba6dd8a5350d59037 /usr/local/bin/kubectx \
      bf81b4a515e96bfb1878e3b85950bd5742d96a5d6b398e737495ab1b3972ef70 /usr/local/bin/kubens \
      | sha256sum --check; \
    chmod +x /usr/local/bin/kubectx /usr/local/bin/kubens

# xh
ARG XH_VERSION=0.26.3
RUN set -eux; \
    source /etc/arch-env; \
    case "$TARGETARCH" in \
      amd64) checksum=cbbf53bd76007d57d95e4bed8ba7fb3b7fcec22af4bdfc1ff119cd5de351e74f ;; \
      arm64) checksum=a45d8cb6c234c6850f9fc2395fc3544ab7691fb511237f00179aedba1bcd525e ;; \
    esac; \
    cd /tmp; \
    archive="xh-v${XH_VERSION}-${MUSL_ARCH}.tar.gz"; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o "$archive" "https://github.com/ducaale/xh/releases/download/v${XH_VERSION}/${archive}"; \
    printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check; \
    tar -xz -C /usr/local/bin --strip-components=1 -f "$archive" --wildcards "*/xh"; \
    rm "$archive"

# oha (load tests) + ganda (many requests in parallel)
ARG OHA_VERSION=1.17.0
ARG GANDA_VERSION=1.1.1
RUN set -eux; \
    case "$TARGETARCH" in \
      amd64) oha_checksum=85c6eb98066b8c8bd513b2dd96fafd8f9863249ea653606bae1ca2e3a75c43d2; \
        archive=ganda_Linux_x86_64.tar.gz; checksum=397f0c9501bb69a1a8b68c92e13e3d23730d3ce0a5eada9f3fbf210cc73186ea ;; \
      arm64) oha_checksum=0b360c858f6277a5fca691d38adbd2dbc8c344d049ddf1a12fee8a762351ea24; \
        archive=ganda_Linux_arm64.tar.gz; checksum=711a873ba7f74862f9dc13b927cf38358ff3060b988360a78ac2223ef1e6415b ;; \
    esac; \
    cd /tmp; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o /usr/local/bin/oha "https://github.com/hatoo/oha/releases/download/v${OHA_VERSION}/oha-linux-${TARGETARCH}"; \
    printf '%s  /usr/local/bin/oha\n' "$oha_checksum" | sha256sum --check; \
    chmod +x /usr/local/bin/oha; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o "$archive" "https://github.com/tednaleid/ganda/releases/download/v${GANDA_VERSION}/${archive}"; \
    printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check; \
    tar -xz --no-same-owner -C /usr/local/bin -f "$archive" ganda; \
    rm "$archive"; \
    oha --version; \
    ganda --version

# lazygit
ARG LAZYGIT_VERSION=0.66.2
RUN set -eux; \
    source /etc/arch-env; \
    cd /tmp; \
    archive="lazygit_${LAZYGIT_VERSION}_linux_${LAZYGIT_ARCH}.tar.gz"; \
    curl -fsSLo "$archive" \
      "https://github.com/jesseduffield/lazygit/releases/download/v${LAZYGIT_VERSION}/${archive}"; \
    curl -fsSLo lazygit-checksums.txt \
      "https://github.com/jesseduffield/lazygit/releases/download/v${LAZYGIT_VERSION}/checksums.txt"; \
    awk -v archive="$archive" '$2 == archive' lazygit-checksums.txt | sha256sum --check; \
    tar -xz -C /usr/local/bin -f "$archive" lazygit; \
    rm "$archive" lazygit-checksums.txt

# delta
ARG DELTA_VERSION=0.20.1
RUN set -eux; \
    source /etc/arch-env; \
    case "$TARGETARCH" in \
      amd64) checksum=50f08c879f84c81ceb220e476491a7f492d2c9c671e79918cc44badf961a6240 ;; \
      arm64) checksum=da7f4338f593572ff426ae153e0870e2fdc72729416eff551b40cdeb67940db8 ;; \
    esac; \
    cd /tmp; \
    archive="delta-${DELTA_VERSION}-${GNU_ARCH}-unknown-linux-gnu.tar.gz"; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o "$archive" "https://github.com/dandavison/delta/releases/download/${DELTA_VERSION}/${archive}"; \
    printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check; \
    tar -xz -C /usr/local/bin --strip-components=1 -f "$archive" --wildcards "*/delta"; \
    rm "$archive"

# gh CLI (apt handles arch natively)
RUN --mount=type=cache,target=/var/cache/apt,sharing=locked \
    --mount=type=cache,target=/var/lib/apt/lists,sharing=locked \
    curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg \
      | dd of=/usr/share/keyrings/githubcli-archive-keyring.gpg \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" \
      > /etc/apt/sources.list.d/github-cli.list \
    && apt-get update && apt-get install -y --no-install-recommends gh

# just
ARG JUST_VERSION=1.59.0
RUN set -eux; \
    source /etc/arch-env; \
    case "$TARGETARCH" in \
      amd64) checksum=409044617b6f06517c1035e55ca38c8c856ff8b650e41bc2aa1ef82d5903a23e ;; \
      arm64) checksum=23871b1702bfd550fb5f901778fd4290ecf2ee034a45a889fbe96d89b188086d ;; \
    esac; \
    cd /tmp; \
    archive="just-${JUST_VERSION}-${MUSL_ARCH}.tar.gz"; \
    curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 --remove-on-error \
      -o "$archive" "https://github.com/casey/just/releases/download/${JUST_VERSION}/${archive}"; \
    printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check; \
    tar -xz --no-same-owner -C /usr/local/bin -f "$archive" just; \
    rm "$archive"; \
    just --version

# DuckDB (SHA256 digests published with the v2.0.0 release assets)
ARG DUCKDB_VERSION=2.0.0
RUN set -eux; \
    case "$TARGETARCH" in \
      amd64) checksum=c6507206baf7793c6013dbd82368469a45f20dc0e17a6f92f204602f652ed2bc ;; \
      arm64) checksum=859e1875d2a9515fbb4bf8871061437a14af82320da68c753f094c4b776348fe ;; \
    esac; \
    cd /tmp; \
    archive="duckdb-cli-linux-${TARGETARCH}.tar.gz"; \
    curl -fsSLo "$archive" \
      "https://github.com/duckdb/duckdb/releases/download/v${DUCKDB_VERSION}/${archive}"; \
    printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check; \
    tar -xz -C /usr/local/bin -f "$archive" duckdb; \
    rm "$archive"

# yq (TARGETARCH works directly)
ARG YQ_VERSION=v4.54.2
RUN set -eux; \
    cd /tmp; \
    curl -fsSLo "yq_linux_${TARGETARCH}" \
      "https://github.com/mikefarah/yq/releases/download/${YQ_VERSION}/yq_linux_${TARGETARCH}"; \
    curl -fsSLo yq-checksums-bsd \
      "https://github.com/mikefarah/yq/releases/download/${YQ_VERSION}/checksums-bsd"; \
    grep -F "SHA256 (yq_linux_${TARGETARCH}) = " yq-checksums-bsd | sha256sum --check; \
    install -m 0755 "yq_linux_${TARGETARCH}" /usr/local/bin/yq; \
    rm "yq_linux_${TARGETARCH}" yq-checksums-bsd; \
    yq --version

# COPY --chmod would also give newly created parent directories mode 0644.
RUN install -d -m 0755 /usr/local/share/workspace/help
COPY --chmod=0644 config/help/jvm.md /usr/local/share/workspace/help/
