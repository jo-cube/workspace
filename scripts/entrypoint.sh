#!/bin/sh
# The image's PATH starts with tool directories that dev can write to. Root must not run programs
# from there, so everything s6-overlay starts gets a fixed PATH. The browser applications and the
# container's command get the image's PATH back.
export WORKSPACE_IMAGE_PATH="/command:$PATH"
export PATH=/command:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
[ "$#" -eq 0 ] || set -- /usr/bin/env PATH="$WORKSPACE_IMAGE_PATH" "$@"
exec /init "$@"
