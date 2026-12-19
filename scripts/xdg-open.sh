#!/bin/sh
# xdg-open for a container without a browser: print the address, so that the person can open it.
# It never runs anything.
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
printf 'Open this address in your browser:\n%s\n' "$1" >&2
# Fail if nobody may have seen it, so that the calling program shows the address itself.
[ -t 2 ] || exit 3
