#!/bin/sh
set -eu

# Docker runs this as root with the image's PATH, which starts with directories that dev can write to.
export PATH=/command:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

check() { curl --noproxy '*' -fsS --max-time 3 "$@" >/dev/null; }

check http://127.0.0.1:8080/health
# Only Caddy can connect to the sockets of the applications.
[ "${ENABLE_CODE:-false}" != "true" ] || check http://127.0.0.1:8080/code/healthz
[ "${ENABLE_JUPYTER:-false}" != "true" ] || check http://127.0.0.1:8080/lab
[ ! -e /run/workspace/mcp ] || check http://localhost/health --unix-socket /run/workspace-mcp/socket

# Docker's timeout leaves child processes behind, so each drop-in gets its own.
for dropin in /etc/workspace-health.d/*.sh; do
  [ -e "$dropin" ] || continue
  timeout 5 sh "$dropin" || { echo "Health check failed: $dropin" >&2; exit 1; }
done
