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

show_address() {
  printf 'Open this address in your browser:\n%s\n' "$1"
}

if [ -t 2 ] && show_address "$1" >&2; then
  exit 0
fi
# Some callers discard both output streams but still have a controlling terminal.
if { show_address "$1" >/dev/tty; } 2>/dev/null; then
  exit 0
fi
show_address "$1" >&2
# Let the caller recover when nobody may have seen the address.
exit 3
