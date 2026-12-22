#!/bin/sh
# A browser helper may itself call xdg-open. Only the outer call should print.
[ -z "${_WORKSPACE_XDG_OPEN:-}" ] || exit 3
LC_ALL=C
if [ "$#" -ne 1 ]; then
  echo "Usage: xdg-open ADDRESS" >&2
  exit 1
fi
case "$1" in
  '' | -* | *[!!-~]*)
    echo "xdg-open: not an address of printable ASCII characters without spaces" >&2
    exit 1
    ;;
esac

callback_port() {
  # Require a single redirect_uri in the query. Decode separators only on a copy.
  printf '%s\n' "${1%%#*}" | awk '
    sub(/^[^?]*[?]/, "") && split("&" $0, parts, "&redirect_uri=") == 2 {
      $0 = parts[2]
      gsub(/%3[Aa]/, ":")
      gsub(/%2[Ff]/, "/")
      if (!sub(/^https?:\/\/(localhost|127\.0\.0\.1):/, "")) next
      sub(/([\/?&]|%3[Ff]).*/, "")
      port = $0 + 0
      if (/^[0-9]+$/ && port > 0 && port <= 65535) print port
    }'
}

show_address() {
  printf 'Open this address in your browser:\n%s\n' "$1" || return 1
  if [ -n "$port" ]; then
    printf 'If the redirect fails, first verify your CLI owns port %s.\n' "$port"
    printf 'Use your workspace URL plus /code/proxy/%s and the unchanged path and query.\n' "$port"
    printf 'Keep both links secret. Check the CLI for confirmation.\n'
  fi
}

port=
browser=
case "$1" in
  http://* | https://*)
    browser=${BROWSER:-}
    port=$(callback_port "$1")
    ;;
esac

# Some callers discard both output streams but still have a controlling terminal.
status=0
if [ -t 2 ] && show_address "$1" >&2; then :
elif { show_address "$1" >/dev/tty; } 2>/dev/null; then :
else
  # Nobody may have seen the address, and a browser helper can claim success without a tab.
  # The subshell keeps a closed pipe from ending this script.
  (show_address "$1" >&2)
  status=3
fi

# Run one executable, never shell text, env options or assignments.
case "$browser" in
  '' | -* | *=*) ;;
  *) env _WORKSPACE_XDG_OPEN=1 "$browser" "$1" </dev/null >/dev/null 2>&1 && exit 0 ;;
esac
exit "$status"
