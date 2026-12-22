#!/bin/sh
# Apply the startup rule (docs/architecture.md#startup-rule): decide once per container start who
# may reach port 8080 and with which credentials. Runs after every startup step, before our services.
#
# Writes to /run/workspace:
#   access         login, localhost, open, or closed
#   app.env        environment for the browser applications, with their credentials; readable by root only
#   jupyter-token  generated Jupyter token when HASHED_PASSWORD is set without JUPYTER_TOKEN; readable by root only
#   notice         launcher warnings about a closed port, MCP startup failure or ignored settings
#   mcp, mcp-*     exist only if MCP is on; see decide-mcp.sh
env_password="${PASSWORD:-}"
env_hashed_password="${HASHED_PASSWORD:-}"
env_jupyter_token="${JUPYTER_TOKEN:-}"
env_mcp_token="${MCP_TOKEN:-}"
env_mcp_max_wait_seconds="${MCP_MAX_WAIT_SECONDS:-}"
env_mcp_read_paths="${MCP_READ_PATHS:-}"
env_mcp_write_paths="${MCP_WRITE_PATHS:-}"
env_allow_no_auth="${WORKSPACE_ALLOW_NO_AUTH:-}"
env_allow_port_scripts="${WORKSPACE_ALLOW_PORT_SCRIPTS:-}"
# Only the launcher knows how the port is published, so the config file has no say in this one.
bind_address="${WORKSPACE_BIND_ADDRESS:-}"

config_file="${WORKSPACE_CONFIG_FILE:-/etc/workspace/config.env}"
if [ -n "${WORKSPACE_CONFIG_FILE:-}" ] && [ ! -r "$config_file" ]; then
  echo "workspace: WORKSPACE_CONFIG_FILE is not readable" >&2
  exit 1
fi
if [ -r "$config_file" ]; then
  # The services read these flags only from the container environment. Preserve unset and empty values.
  code_set="${ENABLE_CODE+yes}"
  jupyter_set="${ENABLE_JUPYTER+yes}"
  env_enable_code="${ENABLE_CODE:-}"
  env_enable_jupyter="${ENABLE_JUPYTER:-}"
  set -a
  . "$config_file"
  set +a
  unset ENABLE_CODE ENABLE_JUPYTER
  [ -z "$code_set" ] || export ENABLE_CODE="$env_enable_code"
  [ -z "$jupyter_set" ] || export ENABLE_JUPYTER="$env_enable_jupyter"
fi
set -eu

PASSWORD="${env_password:-${PASSWORD:-}}"
HASHED_PASSWORD="${env_hashed_password:-${HASHED_PASSWORD:-}}"
JUPYTER_TOKEN="${env_jupyter_token:-${JUPYTER_TOKEN:-}}"
MCP_TOKEN="${env_mcp_token:-${MCP_TOKEN:-}}"
WORKSPACE_ALLOW_NO_AUTH="${env_allow_no_auth:-${WORKSPACE_ALLOW_NO_AUTH:-}}"

notice=
generated_token=
if [ -n "$PASSWORD$HASHED_PASSWORD$JUPYTER_TOKEN" ]; then
  WORKSPACE_ACCESS=login
  echo "workspace: port 8080 is open; the browser applications require a login"
  if [ "${ENABLE_CODE:-}" = true ] && [ -n "$HASHED_PASSWORD" ] && [ -n "$PASSWORD" ]; then
    login_source() {
      if [ -n "$1" ]; then echo 'container environment'; else echo 'config file'; fi
    }
    printf 'workspace: for code-server, HASHED_PASSWORD (%s) overrides PASSWORD (%s)\n' \
      "$(login_source "$env_hashed_password")" "$(login_source "$env_password")"
  fi
  if [ -z "$PASSWORD$HASHED_PASSWORD" ]; then
    PASSWORD="$JUPYTER_TOKEN"
  elif [ -z "$JUPYTER_TOKEN" ] && [ -z "$HASHED_PASSWORD" ]; then
    JUPYTER_TOKEN="$PASSWORD"
  elif [ -z "$JUPYTER_TOKEN" ]; then
    # A hash cannot serve as a token, and code-server ignores PASSWORD when a hash is set.
    JUPYTER_TOKEN="$(od -An -tx1 -N24 /dev/urandom | tr -d ' \n')"
    if [ "${ENABLE_JUPYTER:-}" = true ]; then
      generated_token="$JUPYTER_TOKEN"
      echo "workspace: JUPYTER_TOKEN is not set; generated one for this start; run 'sudo cat /run/workspace/jupyter-token' in the editor's terminal to read it"
    fi
  fi
elif [ "$WORKSPACE_ALLOW_NO_AUTH" = true ]; then
  WORKSPACE_ACCESS=open
  echo "workspace: port 8080 is open without a login (WORKSPACE_ALLOW_NO_AUTH=true); whoever reaches it gets a shell"
else
  case "$bind_address" in
    127.0.0.1 | ::1 | '[::1]')
      WORKSPACE_ACCESS=localhost
      echo "workspace: port 8080 needs no login and answers only to localhost, 127.0.0.1, and [::1]"
      ;;
    *)
      WORKSPACE_ACCESS=closed
      notice="workspace: port 8080 is closed outside the container, because no login is set and the port is not known to be published on loopback only.
workspace: set PASSWORD, HASHED_PASSWORD, or JUPYTER_TOKEN, or keep WORKSPACE_BIND_ADDRESS at 127.0.0.1.
workspace: if your own proxy already asks for a login, set WORKSPACE_ALLOW_NO_AUTH=true instead."
      echo "$notice" >&2
      ;;
  esac
fi
export PASSWORD HASHED_PASSWORD JUPYTER_TOKEN WORKSPACE_ACCESS

umask 022
mkdir -p /run/workspace
printf '%s\n' "$WORKSPACE_ACCESS" > /run/workspace/access
printf '%s' "${notice:+$notice
}" > /run/workspace/notice
# A failure here must not keep the workspace from starting.
rm -f /run/workspace/mcp /run/workspace/mcp-*
if [ -n "$MCP_TOKEN" ]; then
  MCP_MAX_WAIT_SECONDS="${env_mcp_max_wait_seconds:-${MCP_MAX_WAIT_SECONDS:-}}" \
    MCP_READ_PATHS="${env_mcp_read_paths:-${MCP_READ_PATHS:-}}" MCP_WRITE_PATHS="${env_mcp_write_paths:-${MCP_WRITE_PATHS:-}}" \
    WORKSPACE_ALLOW_PORT_SCRIPTS="${env_allow_port_scripts:-${WORKSPACE_ALLOW_PORT_SCRIPTS:-}}" \
    MCP_TOKEN="$MCP_TOKEN" /scripts/decide-mcp.sh "$config_file" ||
    echo "workspace: MCP is off: its startup check failed" | tee -a /run/workspace/notice >&2
elif [ -x /usr/local/libexec/workspace-mcp ]; then
  echo "workspace: MCP is off: MCP_TOKEN is unset or empty"
fi
unset MCP_TOKEN
umask 077
# s6-overlay keeps a copy of the container environment that every user could read. It is used only at boot.
chmod 0700 /run/s6/basedir/env
rm -f /run/workspace/app.env /run/workspace/jupyter-token
if [ -n "$generated_token" ]; then
  printf '%s\n' "$generated_token" > /run/workspace/jupyter-token
fi
PATH="${WORKSPACE_IMAGE_PATH:-$PATH}"
export -p > /run/workspace/app.env
