#!/bin/sh
# The image's PATH starts with tool directories that dev can write to. Root must not run programs
# from there, so everything s6-overlay starts gets a fixed PATH. The browser applications and the
# container's command get the image's PATH back.
export WORKSPACE_IMAGE_PATH="/command:$PATH"
export PATH=/command:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

# Stop with a reason where the platform took away something the workspace needs.
refuse() {
  printf 'workspace: %s\n' "$@" \
    "All requirements: https://github.com/jo-cube/workspace/blob/main/docs/container-requirements.md" >&2
  exit 1
}
[ "$$" -eq 1 ] || refuse "cannot start, because another init is process 1 of this container." \
  "Remove --init (Docker), init: true (Compose), or shareProcessNamespace: true (Kubernetes)."
uid="$(id -u)"
# A command can do its work without the services, so it is not refused.
if [ "$#" -eq 0 ] && ! s6-setuidgid dev true 2>/dev/null; then
  [ "$uid" -eq 0 ] || refuse "cannot start as user $uid: the container must start as root, which runs the services as other users." \
    "Remove --user (Docker) or user: (Compose), or set runAsUser: 0 and runAsNonRoot: false (Kubernetes)."
  refuse "cannot start, because root may not switch to the user dev." \
    "Grant the capabilities SETUID, SETGID, CHOWN, and KILL: --cap-add (Docker), cap_add (Compose), or capabilities.add (Kubernetes)."
fi
[ "$uid" -ne 0 ] || [ -w /run ] || refuse "cannot start, because /run is read-only." \
  "Remove --read-only (Docker), read_only: true (Compose), or readOnlyRootFilesystem: true (Kubernetes), or mount the writable directories that the page lists."

[ "$#" -eq 0 ] || set -- /usr/bin/env PATH="$WORKSPACE_IMAGE_PATH" "$@"
exec /init "$@"
