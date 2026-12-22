#!/bin/sh
# Decide once per container start whether MCP is on (docs/mcp.md). scripts/decide-access.sh runs this if
# MCP_TOKEN is set, with the credentials in the environment and the config file as argument.
#
# On:  writes the SHA-256 of the token to /run/workspace/mcp, readable by root only.
#      Also writes the extra folders that the agent may use to mcp-read and mcp-write,
#      the wait limit to mcp-wait, and creates mcp-port-scripts if WORKSPACE_ALLOW_PORT_SCRIPTS is true.
# Off: says why in the log and in /run/workspace/notice. The rest of the workspace starts as usual.
set -eu

# Even the short-lived checks as agent must not inherit proxy credentials.
unset HTTP_PROXY HTTPS_PROXY NO_PROXY http_proxy https_proxy no_proxy

config_file="$1"
folder=/workspace/agent
server=/usr/local/libexec/workspace-mcp

off() {
  echo "workspace: MCP is off: $*" | tee -a /run/workspace/notice >&2
  exit 0
}

[ -x "$server" ] || off "this image does not include it"
# Without a login, agent could open a shell as dev through the editor or JupyterLab, and from there become root.
[ "$WORKSPACE_ACCESS" = login ] ||
  off "it needs a login for the browser applications; set PASSWORD, HASHED_PASSWORD, or JUPYTER_TOKEN"
# agent can try passwords as fast as the machine allows: JupyterLab does not limit that, and neither does code-server
# for the session cookie. A hash cannot be judged here, but it is its own cookie, and the login form is limited.
guessable() { [ "$(printf %s "$1" | LC_ALL=C.UTF-8 wc -m)" -lt 20 ]; }
if { [ "${ENABLE_CODE:-}" = true ] && [ -z "$HASHED_PASSWORD" ] && guessable "$PASSWORD"; } ||
  { [ "${ENABLE_JUPYTER:-}" = true ] && guessable "$JUPYTER_TOKEN"; }; then
  off "the login for the browser applications (PASSWORD or JUPYTER_TOKEN) is shorter than 20 characters, so the agent could guess it; 'openssl rand -hex 16' makes a good one"
fi
[ "${#MCP_TOKEN}" -ge 32 ] || off "MCP_TOKEN is shorter than 32 characters; 'openssl rand -hex 32' makes a good one"
# What a bearer token may contain. The server relies on it to find the token in what it logs.
case "$MCP_TOKEN" in *[!A-Za-z0-9._~+/=-]*) off "MCP_TOKEN may contain only letters, digits, and the characters . _ ~ + / = -" ;; esac
[ "$MCP_TOKEN" != "$PASSWORD" ] && [ "$MCP_TOKEN" != "$JUPYTER_TOKEN" ] ||
  off "MCP_TOKEN must differ from the other credentials"

# dev creates the folder. Root then gives it to agent, but only while it is empty: a folder with files is the owner's.
if [ ! -e "$folder" ] && [ ! -L "$folder" ]; then
  s6-setuidgid dev mkdir "$folder" || off "dev cannot create $folder"
fi
[ -d "$folder" ] && [ ! -L "$folder" ] || off "$folder is not a directory"
agent="$(id -u agent)"
owned() { [ "$(stat -c %u "$folder")" = "$agent" ]; }
if ! owned; then
  [ -n "$(find "$folder" -maxdepth 0 -empty 2>/dev/null)" ] ||
    off "$folder already exists and does not belong to the user agent; move it away"
  chown -h agent:agent "$folder" 2>/dev/null || true
  owned || off "the file system of $folder does not record who owns a file, as with folders mounted from macOS; mount a volume there (https://github.com/jo-cube/workspace/blob/main/docs/mcp.md#macos)"
  s6-setuidgid agent chmod 2770 "$folder"
fi

mkdir -p /run/workspace-mcp
for directory in /run/workspace-mcp/jobs /run/workspace-mcp/tmp; do
  [ -d "$directory" ] || { mkdir -m 0700 "$directory" && chown agent:agent "$directory"; }
done

# An extra folder that cannot be opened must not keep MCP from starting.
MCP_READ_PATHS="$("$server" folders MCP_READ_PATHS "$config_file" 2>/run/workspace/mcp-notes)" || MCP_READ_PATHS=
MCP_WRITE_PATHS="$("$server" folders MCP_WRITE_PATHS "$config_file" 2>>/run/workspace/mcp-notes)" || MCP_WRITE_PATHS=
printf %s "$MCP_READ_PATHS" > /run/workspace/mcp-read
printf %s "$MCP_WRITE_PATHS" > /run/workspace/mcp-write

# Compare decimal digits as strings so even a number too large for shell arithmetic is safe.
wait_seconds="${MCP_MAX_WAIT_SECONDS:-50}"
wait_seconds="${wait_seconds#"${wait_seconds%%[!0]*}"}"
case "$wait_seconds" in
  [1-9] | [1-4][0-9] | 50) ;;
  *)
    echo "MCP_MAX_WAIT_SECONDS must be a whole number from 1 to 50. Using 50 seconds." >> /run/workspace/mcp-notes
    wait_seconds=50
    ;;
esac
printf %s "$wait_seconds" > /run/workspace/mcp-wait

note="$(s6-setuidgid agent env -i HOME="$folder/.home" \
  MCP_READ_PATHS="$MCP_READ_PATHS" MCP_WRITE_PATHS="$MCP_WRITE_PATHS" \
  "$server" jail server "$config_file" "$server" check "$config_file" 2>&1)" || off "$note"

umask 077
printf %s "$MCP_TOKEN" | sha256sum | cut -d ' ' -f 1 > /run/workspace/mcp
echo "workspace: MCP is on at /mcp; agents work as the user agent in $folder"
if [ "$WORKSPACE_ALLOW_PORT_SCRIPTS" = true ]; then
  : > /run/workspace/mcp-port-scripts
  echo "workspace: forwarded ports may run scripts (WORKSPACE_ALLOW_PORT_SCRIPTS=true): a page that the agent serves, or puts in the place of a stopped app, can control the editor and become root if you open it"
fi
[ -z "$note" ] || printf '%s\n' "$note" >> /run/workspace/mcp-notes
sed 's/^/workspace: /' /run/workspace/mcp-notes
sed -n '/^MCP_/s/^/workspace: /p' /run/workspace/mcp-notes >> /run/workspace/notice
