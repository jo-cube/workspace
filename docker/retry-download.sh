# shellcheck shell=bash
# Sourced by the Go tool builds and the Gradle smoke check.
retry_download() (
  set -o pipefail
  local log attempt status
  log="$(mktemp)" || exit 1
  trap 'rm -f "$log"' EXIT
  for attempt in 1 2 3; do
    if "$@" 2>&1 | tee "$log"; then
      exit 0
    else
      status=$?
    fi
    # A compiler error or a bad checksum won't improve on another try.
    if [ "$attempt" = 3 ] ||
      ! grep -Eiq "(GET|HEAD|reading) ['\"]?https?://" "$log" ||
      ! grep -Eiq ' (408|429|50[0234])([ :]|$)|timeout|timed out|connection reset|unexpected EOF' "$log"; then
      exit "$status"
    fi
    echo "Download failed on attempt $attempt of 3. Retrying in 3 seconds." >&2
    sleep 3
  done
)
