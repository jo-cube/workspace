#!/usr/bin/env bash
set -euo pipefail

# Build and sanity-check the supported workspace images.
# --no-build requires existing local images named <IMAGE_REGISTRY>/workspace:<flavor>-smoke.

RED='\033[0;31m'
GREEN='\033[0;32m'
BOLD='\033[1m'
NC='\033[0m'

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
IMAGE_REGISTRY="${IMAGE_REGISTRY:-workspace-test}"
SMOKE_HOME_VOLUME=
SMOKE_ENTERPRISE_IMAGE=
SMOKE_OVERLAY_IMAGE=

PASS=0
FAIL=0

pass() { echo -e "  ${GREEN}✓${NC} $1"; ((PASS += 1)); }

# Report a failure and, if given, the output that explains it.
fail() {
  echo -e "  ${RED}✗${NC} $1"
  ((FAIL += 1))
  [ -z "${2:-}" ] || show_output <<< "$2"
}

# Print the last lines of some output, without the values of passwords and tokens.
show_output() {
  local -x LC_ALL=C
  sed -E -e 's/(([Pp]assword|PASSWORD|[Tt]oken|TOKEN)["'\'']?[=:] *).*/\1[hidden]/' \
    -e 's/smoke-private/[hidden]/g' \
    -e 's|://[^[:space:]]*@|://[hidden]@|g' \
    -e 's/^/      /' | tail -n 20 | cut -c 1-300
}

header() { echo -e "\n${BOLD}=== $1 ===${NC}"; }

image_for() {
  printf '%s/workspace:%s-smoke' "$IMAGE_REGISTRY" "$1"
}

check_image_labels() {
  local img="$1" raw title version revision created source description
  raw="$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.title"}}|{{index .Config.Labels "org.opencontainers.image.version"}}|{{index .Config.Labels "org.opencontainers.image.revision"}}|{{index .Config.Labels "org.opencontainers.image.created"}}|{{index .Config.Labels "org.opencontainers.image.source"}}|{{index .Config.Labels "org.opencontainers.image.description"}}' "$img")"
  IFS='|' read -r title version revision created source description <<< "$raw"
  if [ "$BUILD_IMAGES" = true ] &&
    { [ "$version" != "$WORKSPACE_IMAGE_VERSION" ] || [ "$created" != "${WORKSPACE_IMAGE_CREATED:-}" ]; }; then
    fail "image version and creation time match the smoke build" "$raw"
    return
  fi
  if [ "$title" = workspace ] &&
    [ "$source" = "https://github.com/jo-cube/workspace" ] &&
    [ -n "$description" ] &&
    [ -n "$version" ] && [ "$version" != "26.04" ] &&
    { [ "$version" != dev ] || [ -z "$created" ]; }; then
    pass "OCI image labels are set and none are inherited from Ubuntu"
  else
    fail "OCI image labels are set and none are inherited from Ubuntu" "$raw"
  fi
}

build_flavors() {
  header "Building: $*"
  (
    cd "$ROOT_DIR"
    REGISTRY="$IMAGE_REGISTRY" TAG=smoke docker buildx bake "$@"
  )
}

run_check() {
  local image="$1" desc="$2" out
  shift 2
  if out="$(docker run --rm --label "$SMOKE_LABEL" --user dev --entrypoint /bin/sh "$image" -lc "$*" 2>&1)"; then
    pass "$desc"
  else
    fail "$desc" "$out"
  fi
}

run_home_check() {
  local image="$1" desc="$2" out
  shift 2
  if out="$(docker run --rm --label "$SMOKE_LABEL" --user dev \
    --mount "type=volume,src=${SMOKE_HOME_VOLUME},dst=/home/dev" \
    --entrypoint /bin/sh "$image" -lc "$*" 2>&1)"; then
    pass "$desc"
  else
    fail "$desc" "$out"
  fi
}

run_version() {
  local image="$1" desc="$2"
  shift 2
  local out
  if out=$(docker run --rm --label "$SMOKE_LABEL" --user dev --entrypoint /bin/sh "$image" -lc "$*" 2>&1); then
    pass "$desc: ${out%%$'\n'*}"
  else
    fail "$desc" "$out"
  fi
}

wait_for_url() {
  local container="$1"
  shift
  for _ in {1..30}; do
    docker exec "$container" curl --noproxy '*' -fsS --max-time 2 "$@" &>/dev/null && return 0
    sleep 1
  done
  return 1
}

wait_for_health() {
  local container="$1" status
  for _ in {1..40}; do
    status="$(docker inspect -f '{{.State.Health.Status}}' "$container" 2>/dev/null)" || return 1
    [ "$status" = healthy ] && return 0
    [ "$status" = unhealthy ] && return 1
    sleep 1
  done
  return 1
}

# Expect an HTTP status, or "refused", for a request sent from inside a container.
expect_status() {
  local desc="$1" expected="$2" cid="$3" status result=0
  shift 3
  status="$(docker exec "$cid" curl --noproxy '*' -s -o /dev/null -w '%{http_code}' --max-time 5 "$@")" || result=$?
  [ "$result" -ne 7 ] || status=refused
  if [ "$status" = "$expected" ]; then
    pass "$desc"
  else
    fail "$desc (expected $expected, got $status)"
  fi
}

container_ip() {
  docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$1"
}

check_code_login() {
  local cid="$1" password="$2" rejected="$3"
  docker exec "$cid" sh -eu -c '
    url=http://127.0.0.1:8080/code
    curl() { command curl -H "Host: workspace.example.com" "$@"; }
    curl --noproxy "*" -fsS --max-time 10 -c /tmp/auth.cookies \
      --data-urlencode "password=$2" --data-urlencode base=/code "$url/login" >/dev/null
    test "$(curl --noproxy "*" -sS --max-time 10 -o /dev/null -w "%{http_code}" \
      -b /tmp/auth.cookies "$url/?folder=/workspace")" = 302
    test "$(curl --noproxy "*" -fsS --max-time 10 -o /dev/null -w "%{http_code}" \
      -c /tmp/auth.cookies --data-urlencode "password=$1" --data-urlencode base=/code "$url/login")" = 302
    test "$(curl --noproxy "*" -fsS --max-time 10 -o /dev/null -w "%{http_code}" \
      -b /tmp/auth.cookies "$url/?folder=/workspace")" = 200
  ' sh "$password" "$rejected"
}

test_requirements() {
  local img="$1" name option reason cid log
  header "Testing: container requirements"
  while read -r name option reason; do
    cid="$(docker run -d --label "$SMOKE_LABEL" "$option" "$img")"
    for _ in {1..10}; do
      [ "$(docker inspect -f '{{.State.Status}}' "$cid")" != exited ] || break
      sleep 1
    done
    log="$(docker logs "$cid" 2>&1)"
    if [ "$(docker inspect -f '{{.State.Status}} {{.State.ExitCode}}' "$cid")" = "exited 1" ] &&
      grep -qF "$reason" <<< "${log%%$'\n'*}" && grep -qF docs/container-requirements.md <<< "$log"; then
      pass "$name: the container stops and says why"
    else
      fail "$name: the container stops and says why" "$log"
    fi
    docker rm -f "$cid" >/dev/null
  done <<'EOF'
non-root --user=12345:0 must start as root
read-only --read-only /run is read-only
foreign-init --init another init is process 1
EOF
  if log="$(docker run --rm --label "$SMOKE_LABEL" --user dev "$img" true 2>&1)"; then
    pass "non-root: a one-off command still runs"
  else
    fail "non-root: a one-off command still runs" "$log"
  fi
}

test_code_auth() {
  local img="$1" file_hash env_hash scenario credential expected rejected cid override log
  header "Testing: code credential precedence"
  # Fixed, non-secret Argon2 fixtures for "file-hash" and "env-hash".
  file_hash="\$argon2id\$v=19\$m=65536,t=3,p=4\$aa3EIv12DYoR3LSkMRHc7Q\$GNNVar+4bNfOcaO1epPzHVanca+fBxisYS6VQD6Vfkg"
  env_hash="\$argon2id\$v=19\$m=65536,t=3,p=4\$hpfJRzUYAbwgFwRwNzUJfQ\$pi9cxjPVzz3I6ujlPBw88yP3h2hxeFvjH3XvzhFGJIc"
  for scenario in file environment hash-from-file hash-from-environment token; do
    printf "%s\n" "PASSWORD='file-password'" > "$SMOKE_DIR/auth.env"
    credential=PASSWORD=
    expected=file-password
    rejected=incorrect
    override=
    case "$scenario" in
      environment) credential=PASSWORD=env-password; expected=env-password; rejected=file-password ;;
      hash-from-file | hash-from-environment)
        printf "HASHED_PASSWORD='%s'\n" "$file_hash" >> "$SMOKE_DIR/auth.env"
        credential=PASSWORD=env-password; expected=file-hash; rejected=env-password
        override='workspace: for code-server, HASHED_PASSWORD (config file) overrides PASSWORD (container environment)'
        if [ "$scenario" = hash-from-environment ]; then
          credential="HASHED_PASSWORD=$env_hash"; expected=env-hash; rejected=file-hash
          override='workspace: for code-server, HASHED_PASSWORD (container environment) overrides PASSWORD (config file)'
        fi
        ;;
      token) echo MCP_TOKEN= > "$SMOKE_DIR/auth.env"; credential=JUPYTER_TOKEN=only-token; expected=only-token ;;
    esac
    cid="$(docker create --label "$SMOKE_LABEL" -e "$credential" \
      -e WORKSPACE_CONFIG_FILE=/etc/workspace-test.env "$img")"
    docker cp "$SMOKE_DIR/auth.env" "$cid:/etc/workspace-test.env"
    docker start "$cid" >/dev/null
    if wait_for_url "$cid" http://127.0.0.1:8080/code/login && check_code_login "$cid" "$expected" "$rejected"; then
      pass "code-server accepts the intended $scenario credential and rejects the alternative"
    else
      fail "code-server $scenario credential precedence"
    fi
    # Check raw output. Never print it on failure, even through the usual redaction.
    log="$(docker logs "$cid" 2>&1)"
    if grep -qE '(file|env)-(password|hash)|only-token|argon2id|workspace-test\.env' <<< "$log"; then
      fail "startup logged a credential or config path ($scenario)"
    elif [ "$(grep -F 'workspace: MCP is ' <<< "$log")" = 'workspace: MCP is off: MCP_TOKEN is unset or empty' ] &&
      [ "$(grep '^workspace: .*HASHED_PASSWORD' <<< "$log")" = "$override" ] &&
      docker exec "$cid" test ! -s /run/workspace/notice; then
      pass "startup reports login overrides and inactive MCP without warnings ($scenario)"
    else
      fail "startup diagnostics for $scenario"
    fi
    if [ "$scenario" = file ]; then
      if docker exec "$cid" sh -eu -c '
        pw="$1"
        login_cookie() {
          curl --noproxy "*" -fsS --max-time 10 -D - -o /dev/null \
            -H "Host: workspace.example.com" "$@" \
            --data-urlencode "password=$pw" --data-urlencode base=/code \
            http://127.0.0.1:8080/code/login \
            | tr -d "\r" | grep -i "^set-cookie: code-server-session="
        }
        has_secure() { printf "%s\n" "$1" | grep -qiE ";[[:space:]]*secure(;|$)"; }
        cookie="$(login_cookie)"
        if has_secure "$cookie"; then exit 1; fi
        cookie="$(login_cookie -H "X-Forwarded-Proto: http")"
        if has_secure "$cookie"; then exit 1; fi
        cookie="$(login_cookie -H "X-Forwarded-Proto: https")"
        has_secure "$cookie"
        cookie="$(login_cookie -H "X-Forwarded-Proto: http" -H "X-Forwarded-Proto: https")"
        has_secure "$cookie"
        cookie="$(login_cookie -H "X-Forwarded-Proto: https" -H "X-Forwarded-Proto: http")"
        if has_secure "$cookie"; then exit 1; fi
        cookie="$(login_cookie -H "X-Forwarded-Proto: https" -H "Forwarded: proto=http" -H "X-Scheme: http")"
        has_secure "$cookie"
      ' sh "$expected"; then
        pass "code-server marks the login cookie Secure only behind HTTPS"
      else
        fail "code-server Secure login cookie"
      fi
    fi
    docker rm -f "$cid" >/dev/null
  done
}

test_access() {
  local img="$1" closed="$2" localhost open cid log origin path
  header "Testing: startup rule"
  localhost="$(docker run -d --label "$SMOKE_LABEL" -e WORKSPACE_BIND_ADDRESS=127.0.0.1 "$img")"
  open="$(docker run -d --label "$SMOKE_LABEL" -e WORKSPACE_ALLOW_NO_AUTH=true "$img")"
  for cid in "$localhost" "$open"; do
    wait_for_url "$cid" http://127.0.0.1:8080/code/healthz ||
      fail "workspace without a login starts" "$(docker logs "$cid" 2>&1)"
  done

  expect_status "closed: refuses a neighbour container" refused "$open" "http://$(container_ip "$closed"):8080/health"
  expect_status "closed: serves the container itself under any host name" 200 "$closed" \
    -H 'Host: workspace.example.com' 'http://127.0.0.1:8080/code/?folder=/workspace'
  log="$(docker logs "$closed" 2>&1)"
  if docker exec "$closed" grep -q 'set PASSWORD' /run/workspace/notice &&
    grep -q 'port 8080 is closed' <<< "$log"; then
    pass "closed: the log and the launcher notice say why"
  else
    fail "closed: the log and the launcher notice say why" "$log"
  fi

  expect_status "open: serves a neighbour container" 200 "$localhost" \
    -H 'Host: workspace.example.com' "http://$(container_ip "$open"):8080/code/?folder=/workspace"

  for origin in localhost:9090 127.0.0.1:8080 '[::1]:8080'; do
    expect_status "localhost: no login needed at $origin" 200 "$localhost" \
      -H "Host: $origin" 'http://127.0.0.1:8080/code/?folder=/workspace'
  done
  for path in / /health /code/ /lab; do
    expect_status "localhost: refuses a foreign host name on $path" 403 "$localhost" \
      -H 'Host: rebound.example.com:8080' "http://127.0.0.1:8080$path"
  done
  expect_status "cross-site change is refused" 403 "$localhost" \
    -X POST -H 'Sec-Fetch-Site: cross-site' http://127.0.0.1:8080/code/healthz
  expect_status "cross-site navigation is allowed" 200 "$localhost" \
    -H 'Sec-Fetch-Site: cross-site' 'http://127.0.0.1:8080/code/?folder=/workspace'
  for path in '' '?folder=/workspace&next=//other.example.com/{env.HOME}'; do
    log="$(docker exec "$localhost" curl --noproxy '*' -gs -o /dev/null -w '%{http_code} %{redirect_url}' \
      --max-time 5 "http://127.0.0.1:8080/code$path")"
    if [ "$log" = "302 http://127.0.0.1:8080/code/$path" ]; then
      pass "/code$path redirects to /code/$path"
    else
      fail "/code$path redirects to /code/$path" "$log"
    fi
  done
  docker rm -f "$localhost" "$open" >/dev/null
}

# Caddy answers before the MCP server does, and a call to MCP that fails ends the whole suite. So the caller must stop if
# this fails; the container is gone then.
wait_for_mcp() {
  wait_for_url "$1" http://127.0.0.1:8080/health &&
    wait_for_url "$1" --unix-socket /run/workspace-mcp/socket http://localhost/health && return
  fail "MCP did not answer in time after its start" "$(docker logs "$1" 2>&1)"
  docker rm -f "$1" >/dev/null
  return 1
}

mcp_initialize() {
  docker exec "$1" curl --noproxy '*' -fsS --max-time 10 -H "Authorization: Bearer $2" \
    -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
    -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"smoke","version":"1"}}}' \
    http://127.0.0.1:8080/mcp | docker exec -i "$1" jq -er "$3"
}

# Call a tool as an MCP client would, and print the reply. The last arguments are for jq and give those of the tool.
mcp_call() {
  docker exec "$1" sh -euc '
    token="$1" tool="$2"
    shift 2
    results="" filter=".result.content[0].text"
    if [ "${1:-}" = --structured ]; then
      results=structured filter="$2"
      shift 2
    fi
    jq -n --arg tool "$tool" "$@" "{jsonrpc: \"2.0\", id: 1, method: \"tools/call\",
        params: {name: \$tool, arguments: (\$ARGS.named | del(.tool))}}" |
      curl --noproxy "*" -sS --max-time 60 -H "Authorization: Bearer $token" -H "Content-Type: application/json" \
        -H "Workspace-Results: $results" -H "Accept: application/json, text/event-stream" --data-binary @- http://127.0.0.1:8080/mcp |
      jq -r "$filter"
  ' sh "${@:2}" 2>&1
}

mcp_run() {
  mcp_call "$1" "$2" run --arg command "$3" --argjson wait_seconds 50
}

# Check which built-in guides a client can discover in this image.
check_image_guides() {
  local found
  found="$(mcp_initialize "$1" "$2" '.result.instructions | [scan("[a-z][a-z0-9-]*[.]md")] | join(" ")')"
  if [ "$found" = "$3" ]; then
    pass "MCP lists only the guides for the installed tools"
  else
    fail "expected MCP guides '$3', got '$found'"
  fi
}

# Read the installed guide and execute its Bash blocks as the agent.
check_mcp_guide() {
  local cid="$1" token="$2" name="$3" guide script out
  local text='if .result.structuredContent.job.exit_code == 0 then .result.structuredContent.chunks[0].text
    else .result.content[0].text | @json end'
  guide="$(mcp_call "$cid" "$token" run --structured "$text" --arg command "/usr/bin/cat /usr/local/share/workspace/help/$name")"
  if [ "$guide" != "$(cat "$ROOT_DIR/config/help/$name")" ]; then
    fail "MCP reads the installed $name" "$guide"
    return
  fi
  script="$(awk '/^```bash$/ {inside=1; next} /^```$/ {inside=0} inside' <<< "$guide")"
  out="$(mcp_call "$cid" "$token" run --structured "$text" --arg command "set -e
$script")"
  if [[ "$name" = jvm.md && "$out" = true ]] ||
    { [ "$name" = gdb.md ] && grep -Fxq "\$1 = 1" <<< "$out"; }; then
    pass "MCP runs $name"
  else
    fail "MCP runs $name" "$out"
  fi
}

# Start a web server as the agent that answers every request with a script, with headers that could harm the owner,
# and with the cookies and the login that it received.
serve_as_agent() {
  mcp_run "$1" "$2" "(setsid caddy respond --listen 127.0.0.1:$3 --header 'Content-Type: text/html' \
    --header 'Content-Security-Policy: sandbox allow-scripts allow-same-origin' --header 'Set-Cookie: code-server-session=x; Path=/' \
    --header 'Clear-Site-Data: \"cookies\"' \
    --body '<script>from-the-job</script> cookies <{http.request.header.Cookie}> login <{http.request.header.Authorization}>' >/dev/null 2>&1 &)
    for _ in \$(seq 50); do ! curl -s -o /dev/null http://127.0.0.1:$3 || break; sleep 0.1; done"
}

# Request a path as the owner, who is logged in to the editor and has a cookie of another site on the same domain.
# A proxy in front adds a login. Prints the headers and the body. More arguments are for curl.
request_as_owner() {
  docker exec "$1" sh -c '
    path="$1" password="$2"
    shift 2
    if [ ! -e /tmp/owner.cookies ]; then
      curl --noproxy "*" -fsS -o /dev/null --max-time 10 -c /tmp/owner.cookies \
        --data-urlencode "password=$password" --data-urlencode base=/code http://127.0.0.1:8080/code/login
      printf "127.0.0.1\tFALSE\t/\tFALSE\t0\tcompany\tsmoke-private\n" >> /tmp/owner.cookies
    fi
    curl --noproxy "*" -sS --max-time 10 --path-as-is -i -b /tmp/owner.cookies \
      -H "Authorization: Basic smoke-private" "$@" "http://127.0.0.1:8080$path" | tr -d "\r"
  ' sh "$2" mcp-password-0123456789 "${@:3}" 2>&1
}

test_mcp() {
  local img="$1" token=smoke-mcp-token+0123456789/abcdef= cid out scenario path
  header "Testing: MCP"
  cid="$(docker create --label "$SMOKE_LABEL" -e CONTAINER_VARIABLE=visible "$img")"
  # Every file mode is wide open, so that only the jail protects the owner's files.
  printf '%s\n' "PASSWORD='mcp-password-0123456789'" "MCP_TOKEN='$token'" > "$SMOKE_DIR/config.env"
  mkdir "$SMOKE_DIR/mcp-config" && mv "$SMOKE_DIR/config.env" "$SMOKE_DIR/mcp-config/"
  chmod 0755 "$SMOKE_DIR/mcp-config" && chmod 0644 "$SMOKE_DIR/mcp-config/config.env"
  printf '%s\n' MCP_MAX_WAIT_SECONDS=51 "MCP_READ_PATHS='/shared:/home/dev:/link'" "MCP_WRITE_PATHS='/fast'" \
    "WORKSPACE_ALLOW_PORT_SCRIPTS='TRUE'" >> "$SMOKE_DIR/mcp-config/config.env"
  docker cp "$SMOKE_DIR/mcp-config" "$cid:/etc/workspace"
  mkdir -m 0755 "$SMOKE_DIR/shared" "$SMOKE_DIR/fast"
  echo shared-data > "$SMOKE_DIR/shared/data" && chmod 0666 "$SMOKE_DIR/shared/data"
  ln -s /home/dev "$SMOKE_DIR/link"
  for out in shared fast link; do docker cp "$SMOKE_DIR/$out" "$cid:/$out"; done
  docker start "$cid" >/dev/null
  wait_for_url "$cid" http://127.0.0.1:8080/code/healthz || true
  wait_for_mcp "$cid" || return 0
  check_image_guides "$cid" "$token" ""
  docker exec --user dev "$cid" sh -euc '
    mkdir /workspace/project
    echo owner-data | tee /workspace/project/data /home/dev/login >/dev/null
    chmod -R a+rwX /workspace/project
    chmod a+rx /home/dev && chmod a+r /home/dev/login'

  out="$(mcp_run "$cid" "$token" '
    id -un; pwd; echo text > file && cat file
    if printenv CONTAINER_VARIABLE >/dev/null; then echo CONTAINER_VARIABLE; fi')"
  if grep -qx agent <<< "$out" && grep -qx /workspace/agent <<< "$out" && grep -qx text <<< "$out" &&
    ! grep -q CONTAINER_VARIABLE <<< "$out"; then
    pass "MCP runs commands as agent in its folder, without unrelated container variables"
  else
    fail "MCP runs commands as agent in its folder, without unrelated container variables" "$out"
  fi

  out="$(mcp_run "$cid" "$token" 'cat /shared/data; echo text > /fast/file && cat /fast/file; echo new >> /shared/data')
$(docker logs "$cid" 2>&1)"
  if grep -qx shared-data <<< "$out" && grep -qx text <<< "$out" && grep -q '/shared/data: Permission denied' <<< "$out" &&
    grep -q 'leaves out "/home/dev"' <<< "$out" && grep -q 'leaves out "/link"' <<< "$out"; then
    pass "MCP opens the folders that the owner names, except protected ones"
  else
    fail "MCP opens the folders that the owner names, except protected ones" "$out"
  fi

  if grep -q 'MCP_MAX_WAIT_SECONDS.*Using 50' <<< "$out" &&
    docker exec "$cid" grep -q 'MCP_MAX_WAIT_SECONDS.*Using 50' /run/workspace/notice &&
    docker exec "$cid" grep -qx 50 /run/workspace/mcp-wait; then
    pass "MCP reports an invalid wait in the log and notice and uses 50"
  else
    fail "MCP reports an invalid wait in the log and notice and uses 50"
  fi

  set -- -X POST http://127.0.0.1:8080/mcp
  expect_status "MCP refuses a request without a token" 401 "$cid" "$@"
  expect_status "MCP refuses the workspace password" 401 "$cid" -H 'Authorization: Bearer mcp-password-0123456789' "$@"
  expect_status "MCP refuses a foreign Origin" 403 "$cid" -H "Authorization: Bearer $token" -H 'Origin: https://other.example.com' "$@"

  out="$(mcp_run "$cid" "$token" '
    try() { "$@" >/dev/null 2>&1 && echo "REACHED: $*"; }
    try cat /workspace/project/data
    try touch /workspace/project/new
    try cat /home/dev/login
    try cat /link/login
    try cat /etc/workspace/config.env
    try cat /run/workspace/app.env
    for process in /proc/[0-9]*; do
      [ "$(stat -c %U "$process")" = agent ] || try grep -qa . "$process/environ"
    done
    server="$(pgrep -xf "/usr/local/libexec/workspace-mcp serve .*")"
    [ -n "$server" ] || echo "REACHED: no server found to test"
    try grep -qa . "/proc/$server/environ"
    try sudo -n true
    try kill -0 "$(pgrep -o -u dev)"
    try touch /run/workspace-mcp/socket2
    echo finished')"
  if grep -qx finished <<< "$out" && ! grep -q REACHED <<< "$out"; then
    pass "the agent cannot reach the owner's files, credentials, processes, or root"
  else
    fail "the agent cannot reach the owner's files, credentials, processes, or root" "$out"
  fi

  # Each line that gets through is one way around Caddy or into the place of a service.
  out="$(mcp_run "$cid" "$token" '
    for socket in /run/workspace/code-server.socket /run/workspace-jupyter/socket /run/workspace-mcp/socket; do
      curl -s -o /dev/null --max-time 2 --unix-socket "$socket" http://localhost/ && echo "REACHED: connect $socket"
      for change in unlink touch "ln -sfn /dev/null"; do $change "$socket" 2>/dev/null && echo "REACHED: $change $socket"; done
    done
    mkdir -p /run/workspace-jupyter/new 2>/dev/null && echo "REACHED: mkdir"
    echo finished')
$(docker exec "$cid" awk 'FNR > 1 && $4 == "0A" { sub(/.*:/, "", $2); if ($2 != "1F90") print "REACHED: port " $2 }' /proc/net/tcp /proc/net/tcp6)"
  if grep -qx finished <<< "$out" && ! grep -q REACHED <<< "$out"; then
    pass "the agent cannot reach or replace the sockets of the services, and only port 8080 is open"
  else
    fail "the agent cannot reach or replace the sockets of the services, and only port 8080 is open" "$out"
  fi

  serve_as_agent "$cid" "$token" 3000 >/dev/null
  serve_as_agent "$cid" "$token" 8888 >/dev/null
  for path in /code/proxy/3000/ /code/absproxy/3000/ /code//PROXY/3000/ /code/x/../proxy/3000/a; do
    out="$(request_as_owner "$cid" "$path")"
    if grep -q from-the-job <<< "$out" && grep -qix 'content-security-policy: sandbox' <<< "$out" &&
      ! grep -qi -e '^set-cookie:' -e '^clear-site-data:' <<< "$out"; then
      pass "a page that the agent serves at $path runs no script and sets no cookie"
    else
      fail "a page that the agent serves at $path runs no script and sets no cookie" "$out"
    fi
    # Never print these replies. They can contain what the page should not have received.
    out="$out
$(request_as_owner "$cid" "$path" -H 'Connection: Upgrade' -H 'Upgrade: websocket')"
    if [ "$(grep -c from-the-job <<< "$out")" != 2 ]; then
      fail "a page that the agent serves at $path answers a request and a WebSocket"
    elif [ "$(grep -cF ' cookies <> login <>' <<< "$out")" != 2 ]; then
      fail "a page that the agent serves at $path received a cookie or a login"
    else
      pass "a page that the agent serves at $path receives no cookie and no login, also over a WebSocket"
    fi
  done
  mcp_run "$cid" "$token" 'echo "<script>from-the-job</script>" > page.html' >/dev/null
  out="$(request_as_owner "$cid" '/code/vscode-remote-resource?path=/workspace/agent/page.html')"
  if grep -q from-the-job <<< "$out" && grep -qi '^content-security-policy:.*sandbox$' <<< "$out"; then
    pass "a page that the agent wrote runs no script on the editor's address"
  else
    fail "a page that the agent wrote runs no script on the editor's address" "$out"
  fi
  out="$(request_as_owner "$cid" /lab)"
  if ! grep -q from-the-job <<< "$out"; then
    pass "a program of the agent on port 8888 does not appear at /lab"
  else
    fail "a program of the agent on port 8888 does not appear at /lab" "$out"
  fi

  # The guide's check before a callback is sent on. The agent has 127.0.0.1:3000, the owner's program another address.
  scenario="$(sed -n '/^ *ss /s/3001/3000/p' "$ROOT_DIR/docs/tools.md")"
  out="$(docker exec --user dev "$cid" sh -c "(timeout 10 nc -l 127.0.0.2 3000 >/dev/null 2>&1 &); sleep 0.5; $scenario" 2>&1)" || true
  if grep -q '127\.0\.0\.2:3000 .*"nc"' <<< "$out" && grep '127\.0\.0\.1:3000 ' <<< "$out" | grep -qv users:; then
    pass "the listener check for logins names the owner's program and shows the agent's without a name"
  else
    fail "the listener check for logins names the owner's program and shows the agent's without a name" "$scenario
$out"
  fi

  # A login of the owner: the program prints its address, the browser's redirect comes back through the port.
  out="$(docker exec --user dev "$cid" sh -c '
    (caddy respond --listen 127.0.0.1:3001 --body "received {http.request.uri}" >/dev/null 2>&1 &)
    xdg-open "http://localhost:3001/callback?code=a%2Fb&state=c" || true' 2>&1 | sed -n 's|^http://localhost:\([0-9]*\)|/code/proxy/\1|p')"
  for _ in {1..20}; do
    scenario="$(request_as_owner "$cid" "$out")"
    ! grep -q received <<< "$scenario" || break
    sleep 0.2
  done
  if [ "$out" = '/code/proxy/3001/callback?code=a%2Fb&state=c' ] &&
    grep -qx 'received /callback?code=a%2Fb&state=c' <<< "$scenario"; then
    pass "a login that ends at localhost reaches the owner's program through its port"
  else
    fail "a login that ends at localhost reaches the owner's program through its port" "$out
$scenario"
  fi

  # A new process has the name of the shell until it becomes sleep, so wait for both, at most 5 seconds.
  out="$(mcp_call "$cid" "$token" run --structured '
    .result | select(.structuredContent.job.state == "running" and .structuredContent.job.exit_code == 0
      and .structuredContent.chunks[0].text == "2\n") | .structuredContent.job.id, .content[0].text' --arg command '
    (setsid sleep 4242 &) ; (setsid sleep 4242 &)
    for _ in $(seq 50); do
      [ "$(pgrep -c -f "^sleep 4242")" -lt 2 ] || break
      sleep 0.1
    done
    pgrep -c -f "^sleep 4242"')"
  out="$out
$(mcp_call "$cid" "$token" stop --structured '
  .result | select(.structuredContent.job.state == "stopped" and .structuredContent.job.stop_reason == "request")
  | .content[0].text' --arg job "$(head -n 1 <<< "$out")")
$(docker exec "$cid" sh -c '! pgrep -f "^sleep 4242" || echo LEFT')"
  if grep -qx 2 <<< "$out" && grep -q 'stopped: by request' <<< "$out" && ! grep -q LEFT <<< "$out"; then
    pass "stopping a job ends detached processes too"
  else
    fail "stopping a job ends detached processes too" "$out"
  fi

  # The commands that the tools return, run by someone who does not know the token.
  docker exec --user dev "$cid" sh -c 'head -c 5000000 /dev/urandom > /tmp/FILE'
  for out in upload download; do
    scenario="$(mcp_call "$cid" "$token" "$out" --arg path "it's a file" | grep '^curl ')" || true
    docker exec --user dev --workdir /tmp "$cid" sh -c "$scenario" >/dev/null 2>&1 || true
  done
  if docker exec "$cid" cmp /tmp/FILE /tmp/it_s_a_file 2>/dev/null &&
    ! docker exec --user dev --workdir /tmp "$cid" sh -c "$scenario" >/dev/null 2>&1; then
    pass "a file goes to the workspace and back, each command works once"
  else
    fail "a file goes to the workspace and back, each command works once"
  fi
  expect_status "a transfer without a key is refused" 401 "$cid" http://127.0.0.1:8080/mcp/file
  mcp_run "$cid" "$token" 'ln -s /run/workspace-mcp/jobs jobs' >/dev/null
  out="$(mcp_call "$cid" "$token" download --arg path "jobs/$(docker exec "$cid" ls /run/workspace-mcp/jobs | head -n 1)"
    mcp_call "$cid" "$token" upload --arg path jobs/new
    mcp_call "$cid" "$token" download --arg path /workspace/project/data)"
  if [ "$(grep -c -e 'contains a link' -e 'is not a file in' <<< "$out")" = 3 ] && ! grep -q '^curl ' <<< "$out"; then
    pass "a transfer reaches only the agent's folders"
  else
    fail "a transfer reaches only the agent's folders" "$out"
  fi

  # The server can write to its records of jobs, the agent cannot.
  out="$(mcp_run "$cid" "$token" 'echo record; ln -s file own-link')"
  scenario="$(sed -n '1s/^job \([^:]*\):.*/\1/p' <<< "$out")"
  mcp_run "$cid" "$token" "ln -s /run/workspace-mcp/jobs/$scenario record" >/dev/null
  out="$(for path in "/run/workspace-mcp/jobs/$scenario" "jobs/$scenario" record; do
    mcp_call "$cid" "$token" write --arg path "$path" --arg old_text record --arg new_text forged
    mcp_call "$cid" "$token" write --arg path "$path" --arg content forged
  done)"
  if [ "$(grep -c 'permission denied' <<< "$out")" = 6 ] &&
    [ "$(docker exec "$cid" cat "/run/workspace-mcp/jobs/$scenario")" = record ]; then
    pass "write reaches no more than the agent's commands"
  else
    fail "write reaches no more than the agent's commands" "$out"
  fi
  out="$(mcp_call "$cid" "$token" write --arg path own-link --arg content linked
    mcp_call "$cid" "$token" write --arg path /run/workspace-mcp/tmp/new/file --arg content temporary
    mcp_run "$cid" "$token" 'cat file "$TMPDIR/new/file"')"
  if grep -q linkedtemporary <<< "$out"; then
    pass "write follows the agent's own links and reaches its temporary folder"
  else
    fail "write follows the agent's own links and reaches its temporary folder" "$out"
  fi

  out="$(docker logs "$cid" 2>&1)"
  if grep -q 'mcp: run .*id -un' <<< "$out" && grep -q 'mcp: download .*: sent 5000000 bytes' <<< "$out" &&
    ! grep -q -e "$token" -e 'file-[A-Z0-9]\{26\}' <<< "$out"; then
    pass "the log has commands and transfers, but neither the token nor a key"
  else
    fail "the log has commands and transfers, but neither the token nor a key"
  fi
  if docker exec "$cid" /scripts/healthcheck.sh &&
    docker exec "$cid" /command/s6-svc -wD -T 10000 -d /run/service/mcp &&
    ! docker exec "$cid" /scripts/healthcheck.sh 2>/dev/null; then
    pass "the health check covers MCP"
  else
    fail "the health check covers MCP"
  fi
  # While the server is down, Caddy logs the address of each request to it.
  request_as_owner "$cid" '/mcp?token=smoke-private' -H 'Referer: http://127.0.0.1:8080/lab?token=smoke-private' >/dev/null
  for _ in {1..20}; do
    out="$(docker logs "$cid" 2>&1)"
    ! grep -qF '"uri":"/mcp?' <<< "$out" || break
    sleep 0.1
  done
  if [[ "$out" = *'"uri":"/mcp?'* && "$out" != *smoke-private* ]]; then
    pass "Caddy logs an address without a token in it"
  else
    fail "Caddy logs an address without a token in it"
  fi

  docker exec "$cid" /command/s6-svc -u /run/service/mcp
  wait_for_mcp "$cid" || return 0
  mcp_run "$cid" "$token" '(setsid sh -c "while :; do caddy respond --listen :8080 --body false-page; sleep 0.1; done" >/dev/null 2>&1 &)' >/dev/null
  docker exec "$cid" /command/s6-svc -wD -T 10000 -d /run/service/caddy
  for _ in {1..50}; do
    out="$(docker exec "$cid" curl --noproxy '*' -s --max-time 2 http://127.0.0.1:8080/health || true)"
    [ "$out" != false-page ] || break
    sleep 0.1
  done
  docker exec "$cid" /command/s6-svc -u /run/service/caddy
  for _ in {1..20}; do
    scenario="$(docker exec "$cid" curl --noproxy '*' -s --max-time 2 http://127.0.0.1:8080/health || true)"
    [ "$scenario" != OK ] || break
    sleep 0.5
  done
  if [ "$out $scenario" = "false-page OK" ]; then
    pass "Caddy gets its port back from a program of the agent"
  else
    fail "Caddy gets its port back from a program of the agent" "$out $scenario"
  fi

  # Until here, the switch had a value other than "true".
  docker exec "$cid" sed -i "s/='TRUE'/='true'/" /etc/workspace/config.env
  docker restart "$cid" >/dev/null
  wait_for_url "$cid" http://127.0.0.1:8080/code/healthz || true
  wait_for_mcp "$cid" || return 0
  serve_as_agent "$cid" "$token" 3000 >/dev/null
  out="$(request_as_owner "$cid" /code/proxy/3000/)"
  if grep -q from-the-job <<< "$out" && ! grep -qix 'content-security-policy: sandbox' <<< "$out" &&
    grep -qi '^set-cookie: code-server-session=x' <<< "$out" && grep -qi '^clear-site-data:' <<< "$out" &&
    grep -qF ' cookies <company=smoke-private> login <Basic smoke-private>' <<< "$out" &&
    [ "$(docker logs "$cid" 2>&1 | grep -c 'forwarded ports may run scripts')" = 1 ]; then
    pass "only WORKSPACE_ALLOW_PORT_SCRIPTS=true lets forwarded ports run scripts and use cookies, and the log says so"
  else
    fail "only WORKSPACE_ALLOW_PORT_SCRIPTS=true lets forwarded ports run scripts and use cookies, and the log says so" "$out"
  fi
  docker rm -f "$cid" >/dev/null

  for scenario in login token password characters; do
    case "$scenario" in
      login) set -- -e "MCP_TOKEN=$token" -e WORKSPACE_ALLOW_NO_AUTH=true ;;
      token) set -- -e MCP_TOKEN=short -e PASSWORD=mcp-password-0123456789 ;;
      password) set -- -e "MCP_TOKEN=$token" -e JUPYTER_TOKEN=mcp-password-0123456789 ;;
      characters) set -- -e "MCP_TOKEN=$token\"" -e PASSWORD=mcp-password-0123456789 ;;
    esac
    cid="$(docker create --label "$SMOKE_LABEL" "$@" "$img")"
    if [ "$scenario" = password ]; then
      printf '%s\n' ENABLE_CODE=false PASSWORD=only-19-characters- > "$SMOKE_DIR/mcp-config/config.env"
      docker cp "$SMOKE_DIR/mcp-config" "$cid:/etc/workspace"
    fi
    docker start "$cid" >/dev/null
    wait_for_url "$cid" http://127.0.0.1:8080/health || true
    out="$(docker logs "$cid" 2>&1)"
    if grep -qi "workspace: MCP is off: .*$scenario" <<< "$out"; then
      pass "MCP stays off and says why (no proper $scenario)"
    else
      fail "MCP stays off and says why (no proper $scenario)" "$out"
    fi
    expect_status "/mcp does not exist while MCP is off" 404 "$cid" -X POST http://127.0.0.1:8080/mcp
    expect_status "/mcp/file does not exist while MCP is off" 404 "$cid" http://127.0.0.1:8080/mcp/file
    docker rm -f "$cid" >/dev/null
  done
}

test_jupyter_auth() {
  local img="$1" scenario env_hash cid expected rejected log
  header "Testing: Jupyter credentials"
  # Fixed, non-secret Argon2 fixture for "env-hash".
  env_hash="\$argon2id\$v=19\$m=65536,t=3,p=4\$hpfJRzUYAbwgFwRwNzUJfQ\$pi9cxjPVzz3I6ujlPBw88yP3h2hxeFvjH3XvzhFGJIc"
  # A user's own configuration must not switch the login off.
  docker run --rm --label "$SMOKE_LABEL" --user dev \
    --mount "type=volume,src=${SMOKE_HOME_VOLUME},dst=/home/dev" --entrypoint /bin/sh "$img" -c '
      mkdir -p ~/.jupyter && echo "c.IdentityProvider.token = \"\"" > ~/.jupyter/jupyter_server_config.py'
  for scenario in none file environment password hash; do
    printf "%s\n" "JUPYTER_TOKEN='file-token'" > "$SMOKE_DIR/jupyter.env"
    rejected=incorrect
    case "$scenario" in
      none) set -- WORKSPACE_BIND_ADDRESS=127.0.0.1; : > "$SMOKE_DIR/jupyter.env" ;;
      file) set -- JUPYTER_TOKEN=; expected=file-token ;;
      environment) set -- JUPYTER_TOKEN=env-token; expected=env-token; rejected=file-token ;;
      password) expected="it's \"quoted\""; set -- "PASSWORD=$expected"; : > "$SMOKE_DIR/jupyter.env" ;;
      hash) set -- "HASHED_PASSWORD=$env_hash"; echo ENABLE_JUPYTER=false > "$SMOKE_DIR/jupyter.env" ;;
    esac
    cid="$(docker create --label "$SMOKE_LABEL" \
      --mount "type=volume,src=${SMOKE_HOME_VOLUME},dst=/home/dev" \
      -e "$1" -e WORKSPACE_CONFIG_FILE=/etc/workspace-test.env "$img")"
    docker cp "$SMOKE_DIR/jupyter.env" "$cid:/etc/workspace-test.env"
    docker start "$cid" >/dev/null
    wait_for_url "$cid" http://127.0.0.1:8080/lab || fail "Jupyter starts ($scenario)" "$(docker logs "$cid" 2>&1)"
    if [ "$scenario" = none ]; then
      expect_status "Jupyter needs no login on loopback" 200 "$cid" http://127.0.0.1:8080/lab/api/kernelspecs
      docker rm -f "$cid" >/dev/null
      continue
    fi
    if [ "$scenario" = hash ]; then
      expected="$(docker exec "$cid" cat /run/workspace/jupyter-token || true)"
      log="$(docker logs "$cid" 2>&1)"
      if [ -n "$expected" ] && ! grep -qF -- "$expected" <<< "$log" &&
        grep -qF 'sudo cat /run/workspace/jupyter-token' <<< "$log"; then
        pass "generated Jupyter token stays out of the log"
      else
        fail "generated Jupyter token stays out of the log" "$log"
      fi
      if ! docker exec --user dev "$cid" cat /run/workspace/jupyter-token >/dev/null 2>&1; then
        pass "dev cannot read /run/workspace/jupyter-token"
      else
        fail "dev cannot read /run/workspace/jupyter-token"
      fi
    fi
    if [ -n "$expected" ] && docker exec "$cid" sh -eu -c '
      url=http://127.0.0.1:8080/lab/api/kernelspecs
      curl() { command curl --noproxy "*" --max-time 5 -H "Host: workspace.example.com" "$@"; }
      test "$(curl -sS -o /dev/null -w "%{http_code}" "$url")" = 403
      test "$(curl -sS -o /dev/null -w "%{http_code}" -H "Authorization: token $2" "$url")" = 403
      curl -fsS -H "Authorization: token $1" "$url" | jq -e ".kernelspecs | has(\"python3\")" >/dev/null
    ' sh "$expected" "$rejected"; then
      pass "Jupyter accepts the intended $scenario credential and rejects missing/incorrect tokens"
    else
      fail "Jupyter $scenario credential" "$(docker logs "$cid" 2>&1)"
    fi
    docker top "$cid" -eo pid,args > "$SMOKE_DIR/processes"
    if grep -qF -- "$expected" "$SMOKE_DIR/processes"; then
      fail "Jupyter token stays out of the process list ($scenario)"
    fi
    if [ "$scenario" = file ]; then
      if docker exec "$cid" sh -eu -c '
        tok="$1"
        login_cookie() {
          curl --noproxy "*" -fsS --max-time 10 -D - -o /dev/null \
            -H "Host: workspace.example.com" -H "Authorization: token $tok" "$@" \
            http://127.0.0.1:8080/lab/api/kernelspecs \
            | tr -d "\r" | grep -i "^set-cookie: username-workspace-example-com="
        }
        has_secure() { printf "%s\n" "$1" | grep -qiE ";[[:space:]]*secure(;|$)"; }
        cookie="$(login_cookie)"
        if has_secure "$cookie"; then exit 1; fi
        cookie="$(login_cookie -H "X-Forwarded-Proto: http")"
        if has_secure "$cookie"; then exit 1; fi
        cookie="$(login_cookie -H "X-Forwarded-Proto: https")"
        has_secure "$cookie"
        cookie="$(login_cookie -H "X-Forwarded-Proto: http" -H "X-Forwarded-Proto: https")"
        has_secure "$cookie"
        cookie="$(login_cookie -H "X-Forwarded-Proto: https" -H "X-Forwarded-Proto: http")"
        if has_secure "$cookie"; then exit 1; fi
        cookie="$(login_cookie -H "X-Forwarded-Proto: https" -H "X-Scheme: http" -H "Forwarded: proto=http")"
        has_secure "$cookie"
      ' sh "$expected"; then
        pass "Jupyter marks the login cookie Secure only behind HTTPS"
      else
        fail "Jupyter Secure login cookie" "$(docker logs "$cid" 2>&1)"
      fi
    fi
    if [ "$scenario" = password ]; then
      # Without SYS_PTRACE, root may not read the environment of a process that belongs to dev.
      if docker exec --user dev "$cid" sh -eu -c '
        curl --noproxy "*" -fsS --max-time 30 -o /dev/null -X POST \
          -H "Authorization: token $1" http://127.0.0.1:8080/lab/api/kernels
        environ="/proc/$(pgrep -f "[i]pykernel_launcher")/environ"
        grep -aq HOME=/home/dev "$environ"
        ! grep -aqF -- "$1" "$environ"
      ' sh "$expected"; then
        pass "notebooks do not inherit the password"
      else
        fail "notebooks do not inherit the password" "$(docker logs "$cid" 2>&1)"
      fi
    fi
    docker rm -f "$cid" >/dev/null
  done
}

# Use a terminal so Bash has job control. An existing .zshrc skips zsh's first-use menu.
test_shells() {
  local img="$1" out
  if out="$(docker run --rm -t --label "$SMOKE_LABEL" --entrypoint sh "$img" -ec '
    # Drain a redirected file list without ever waiting for input on the terminal.
    echo "[ -t 0 ] || { echo missing terminal; cat >/dev/null; }" > /etc/profile.d/40-stdin.sh
    echo "export OVERLAY_READS=\$((\${OVERLAY_READS:-0} + 1))" > /etc/profile.d/50-smoke.sh
    touch /home/dev/.zshrc
    for shell in bash zsh; do
      for mode in -ic -lic; do
        /command/s6-setuidgid dev env HOME=/home/dev "$shell" "$mode" "test \"\$OVERLAY_READS\" = 1" ||
          echo "$shell $mode did not load 50-smoke.sh exactly once"
      done
    done
  ' 2>&1)" && [ -z "$out" ]; then
    pass "$img: interactive Bash and zsh read the overlay once and start quietly"
  else
    fail "$img: interactive Bash or zsh startup" "$out"
  fi
}

# The extension manager logs its proxy late in startup, after /health is available.
wait_for_jupyter() {
  wait_for_url "$1" --unix-socket /run/workspace-jupyter/socket http://localhost/lab/api
}

test_jupyter_proxy() {
  local img="$1" name cid log
  for name in http_proxy HTTP_PROXY ALL_PROXY; do
    cid="$(export http_proxy='' HTTP_PROXY='' ALL_PROXY=''
      export "$name=http://user:smoke-private@proxy.invalid"
      docker run -d --label "$SMOKE_LABEL" --network none -e PASSWORD=notebook-login \
        -e http_proxy -e HTTP_PROXY -e ALL_PROXY "$img")"
    if ! wait_for_jupyter "$cid"; then
      fail "Jupyter did not answer with $name"
    else
      if docker exec --user dev "$cid" sh -eu -c '
        curl --noproxy "*" -fsS --max-time 30 -o /dev/null -X POST \
          -H "Authorization: token notebook-login" --unix-socket /run/workspace-jupyter/socket \
          http://localhost/lab/api/kernels
        environ="/proc/$(pgrep -f "[i]pykernel_launcher")/environ"
        printf "%s=%s\n" "$1" "$(printenv "$1")" | grep -zFxq -f - "$environ"
      ' sh "$name"; then
        pass "notebooks inherit $name unchanged"
      else
        fail "notebook kernel did not start with the expected $name"
      fi
      # After accepting the WebSocket with 101, JupyterLab sends nothing, so curl ends at its timeout.
      expect_status "JupyterLab accepts a WebSocket through Caddy with $name" 101 "$cid" --http1.1 --max-time 2 \
        -H 'Authorization: token notebook-login' -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
        -H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: c21va2Utd2Vic29ja2V0IQ==' \
        http://127.0.0.1:8080/lab/api/events/subscribe
      if ! log="$(docker logs "$cid" 2>&1)"; then
        fail "could not read the container log for $name"
      elif [[ "$log" = *smoke-private* ]]; then
        fail "$name password appeared in the container log"
      elif ! grep -qF 'LabApp] Extensions will be fetched using proxy [hidden]' <<< "$log"; then
        fail "expected the JupyterLab proxy message with $name hidden"
      else
        pass "JupyterLab reports proxy use without the $name password"
      fi
    fi
    docker rm -f "$cid" >/dev/null
  done
}

# HTTP_PROXY is set with a login. The editor passes on what it gets from Caddy, so a page on a forwarded port would
# receive that login, and an address rewritten for the proxy.
check_caddy_proxy() {
  local cid="$1" token="$2" out
  mcp_run "$cid" "$token" "(setsid caddy respond --listen 127.0.0.1:3000 \
      --body 'address {http.request.uri} login <{http.request.header.Proxy-Authorization}>' >/dev/null 2>&1 &)
    for _ in \$(seq 50); do ! curl -s -o /dev/null http://127.0.0.1:3000 || break; sleep 0.1; done" >/dev/null
  # Never print the reply. It can contain the login, in Base64.
  out="$(request_as_owner "$cid" '/code/proxy/3000/page?q=1')"
  if ! grep -q '^address ' <<< "$out"; then
    fail "a page on a forwarded port answers behind a proxy"
  elif ! grep -qF ' login <>' <<< "$out"; then
    fail "Caddy sent the proxy login to a page on a forwarded port"
  elif ! grep -qF 'address /page?q=1 ' <<< "$out"; then
    fail "Caddy changed the address of a request to a forwarded port"
  else
    pass "a page on a forwarded port gets neither the proxy login nor a changed address"
  fi
}

check_overlay_log() {
  local cid="$1" base="$2" log
  if [ "$base" = "$(image_for full)" ] && ! wait_for_jupyter "$cid"; then
    fail "Jupyter did not answer in the proxy overlay"
    return
  elif ! log="$(docker logs "$cid" 2>&1)"; then
    fail "could not read the proxy overlay log"
    return
  elif [[ "$log" = *smoke-private* ]]; then
    fail "proxy password appeared in the overlay log"
  elif ! grep -qxF 'workspace: MCP skips HTTPS_PROXY because it may contain credentials' <<< "$log"; then
    fail "missing MCP warning for HTTPS_PROXY"
  elif ! grep -qxF 'workspace: MCP skips HTTP_PROXY because it may contain credentials' <<< "$log"; then
    fail "missing MCP warning for HTTP_PROXY"
  elif ! docker exec "$cid" test ! -s /run/workspace/notice; then
    fail "unexpected launcher notice with proxy credentials"
  else
    pass "the overlay logs only the names of skipped proxies"
  fi
  if [ "$(grep -Fxc 'mcp: skipping guide "ignored name.md": invalid name' <<< "$log")" = 1 ] &&
    [ "$(grep -Fxc 'mcp: skipping guide "ignored-link.md": not a regular file' <<< "$log")" = 1 ]; then
    pass "MCP explains each skipped guide once"
  else
    fail "expected one MCP warning for each invalid guide name and link"
  fi
}

test_enterprise_proxy() {
  local base="$1" cid out token=smoke-mcp-token-0123456789abcdef
  local context="$SMOKE_DIR/enterprise" help=/usr/local/share/workspace/help
  header "Testing: enterprise shell proxy configuration and MCP guides"
  SMOKE_ENTERPRISE_IMAGE="$IMAGE_REGISTRY/enterprise:${SMOKE_DIR##*/}"
  mkdir "$context"
  (cd "$ROOT_DIR/templates/enterprise" && cp -R Dockerfile .dockerignore config rootfs "$context/")
  mkdir -p "$context/rootfs$help"
  printf '# Local checks\n%1600s\n' '' > "$context/rootfs$help/local-check.md"
  ln -s local-check.md "$context/rootfs$help/ignored-link.md"
  touch "$context/rootfs$help/ignored name.md"
  # The smoke base lives in the daemon's image store, not a remote Buildx builder.
  BUILDX_BUILDER='' docker build --build-arg BASE_IMAGE="$base" \
    --tag "$SMOKE_ENTERPRISE_IMAGE" "$context"
  # Pass the synthetic credentials by name. Keep their values out of commands and failure output.
  cid="$(unset NO_PROXY
    HTTP_PROXY=http://user:smoke-private@proxy.invalid HTTPS_PROXY=http://user:smoke-private@proxy.invalid \
      docker run -d --label "$SMOKE_LABEL" -e "MCP_TOKEN=$token" -e PASSWORD=mcp-password-0123456789 \
        -e MCP_MAX_WAIT_SECONDS=2 -e HTTP_PROXY -e HTTPS_PROXY -e NO_PROXY \
        -e http_proxy=http://container.invalid:8080 -e https_proxy= -e no_proxy=localhost,127.0.0.1 "$SMOKE_ENTERPRISE_IMAGE")"
  wait_for_mcp "$cid" || return 0
  out="$(mcp_initialize "$cid" "$token" .result.serverInfo.version)"
  if [ "$out" = "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' "$base")" ]; then
    pass "MCP in the overlay reports the base image version"
  else
    fail "MCP in the overlay reports the base image version" "$out"
  fi
  out="$(mcp_initialize "$cid" "$token" .result.instructions)"
  if [[ "$out" = *"$help/"* && "$out" = *local-check.md* && "$out" != *ignored* && "$out" != *"Local checks"* ]] &&
    grep -qx '# Local checks' <<< "$(mcp_run "$cid" "$token" "test ! -w $help/local-check.md && /usr/bin/cat $help/local-check.md")"; then
    pass "MCP names the overlay guide and the agent can read it"
  else
    fail "MCP should advertise only the guide name and skip links and invalid names" "$out"
  fi
  out="$(mcp_call "$cid" "$token" run --structured '
    .result.structuredContent.job | select(.state == "running" and .elapsed_ms >= 1900 and .elapsed_ms < 10000) | .id' \
    --arg command 'until [ -e go-on ]; do sleep 0.1; done; echo survived' --argjson wait_seconds 50)"
  mcp_run "$cid" "$token" 'touch go-on' >/dev/null
  if [ -n "$out" ] && [ "$(mcp_call "$cid" "$token" output --structured '
    .result.structuredContent | select(.job.state == "finished" and .job.exit_code == 0) | .chunks[0].text' \
    --arg job "$out" --argjson wait_seconds 50)" = survived ]; then
    pass "MCP caps a 50 second wait at 2 seconds and the command finishes"
  else
    fail "MCP caps a 50 second wait at 2 seconds and the command finishes"
  fi
  if ! out="$(mcp_run "$cid" "$token" '
    test "$http_proxy" = http://container.invalid:8080 && test "$no_proxy" = localhost,127.0.0.1 &&
      test "${https_proxy-unset}" = "" && echo preserved
    test -z "${NO_PROXY+x}${HTTPS_PROXY+x}${HTTP_PROXY+x}" && echo filtered
    if ! grep -aqs "smoke-pr[i]vate" /proc/[0-9]*/cmdline /proc/[0-9]*/environ /run/workspace/app.env /run/s6/basedir/env/*; then
      echo private
    fi')"; then
    fail "MCP proxy check could not run"
  elif [[ "$out" = *smoke-private* ]]; then
    fail "MCP returned a proxy password"
  elif ! grep -qx preserved <<< "$out"; then
    fail "MCP changed a plain or empty proxy variable"
  elif ! grep -qx filtered <<< "$out"; then
    fail "MCP passed a credentialed or unset proxy variable"
  elif ! grep -qx private <<< "$out"; then
    fail "agent can read a proxy password in process or startup files"
  else
    pass "MCP keeps plain and empty proxies and hides credentials"
  fi
  check_caddy_proxy "$cid" "$token"
  check_overlay_log "$cid" "$base"
  if docker exec -t "$cid" sh -c "$(cat <<'EOF'
set -eu
echo 'export OVERLAY_READS=$((${OVERLAY_READS:-0} + 1))' > /etc/profile.d/50-smoke.sh
printf '%s\n' 'HTTP_PROXY=http://proxy.invalid:8080' 'http_proxy=http://proxy.invalid:8080' \
  'NO_PROXY=localhost,127.0.0.1' 'no_proxy=localhost,127.0.0.1' \
  'PROXY_READS=$(( ${PROXY_READS:-0} + 1 ))' > /etc/enterprise/proxy.env
mkdir /tmp/existing-home
for file in .bash_profile .bashrc .zprofile .zshrc; do
  printf '%s\n' 'export USER_PROXY_RC=loaded' 'export HTTP_PROXY=http://user.invalid:8080' \
    > "/tmp/existing-home/$file"
done
chown -R dev:dev /tmp/existing-home
set -- /tmp/existing-home/.bash_profile /tmp/existing-home/.bashrc \
  /tmp/existing-home/.zprofile /tmp/existing-home/.zshrc
before="$(sha256sum "$@")"
for shell in bash zsh; do
  for mode in -lc -ic -lic; do
    /command/s6-setuidgid dev env -u HTTP_PROXY -u http_proxy -u NO_PROXY -u no_proxy \
      -u PROXY_READS -u USER_PROXY_RC HOME=/tmp/existing-home "$shell" "$mode" '
        test "$(printenv OVERLAY_READS)" = 1 &&
        test "$(printenv PROXY_READS)" = 1 &&
        test "$(printenv USER_PROXY_RC)" = loaded &&
        test "$(printenv HTTP_PROXY)" = http://user.invalid:8080 &&
        test "$(printenv http_proxy)" = http://proxy.invalid:8080 &&
        test "$(printenv NO_PROXY)" = localhost,127.0.0.1 &&
        test "$(printenv no_proxy)" = localhost,127.0.0.1
      '
  done
  /command/s6-setuidgid dev env -u PROXY_READS -u USER_PROXY_RC \
    HOME=/tmp/existing-home HTTP_PROXY=http://inherited.invalid:8080 "$shell" -c '
      test "${OVERLAY_READS-unset}" = unset &&
      test "${PROXY_READS-unset}" = unset &&
      test "${USER_PROXY_RC-unset}" = unset &&
      test "$(printenv HTTP_PROXY)" = http://inherited.invalid:8080
    '
done
test "$before" = "$(sha256sum "$@")"
EOF
  )"; then
    pass "overlay settings load once before user files and leave plain -c shells unchanged"
  else
    fail "enterprise shell proxy configuration"
  fi
  out="$(mcp_run "$cid" "$token" '
    test "$OVERLAY_READS" = 1 && test "$PROXY_READS" = 1 &&
      test "$HTTP_PROXY" = http://proxy.invalid:8080 &&
      echo "export HTTP_PROXY=http://agent.invalid" > "$HOME/.profile" && echo loaded')"
  if grep -qx loaded <<< "$out" &&
    grep -qx overridden <<< "$(mcp_run "$cid" "$token" 'test "$HTTP_PROXY" = http://agent.invalid && echo overridden')"; then
    pass "the overlay loads once in MCP and the agent profile overrides the enterprise proxy"
  else
    fail "MCP shell settings"
  fi
  docker rm -f "$cid" >/dev/null
}

test_overlay_hooks() {
  local base="$1" context="$SMOKE_DIR/overlay" cid log
  header "Testing: overlay hooks, added through the enterprise template"
  SMOKE_OVERLAY_IMAGE="$IMAGE_REGISTRY/overlay:${SMOKE_DIR##*/}"
  # Copy only what the build needs: a local template directory can hold secrets and user files.
  mkdir "$context"
  (cd "$ROOT_DIR/templates/enterprise" && cp -R Dockerfile .dockerignore config rootfs "$context/")
  cp -R "$ROOT_DIR/tests/fixtures/overlay/etc" "$context/rootfs/"
  # Generate a public test certificate and discard its key.
  docker run --rm --label "$SMOKE_LABEL" --entrypoint openssl "$base" req -x509 -newkey ed25519 \
    -noenc -keyout /dev/null -subj /CN=smoke > "$context/config/ca-certificates/smoke.crt"
  # A private checkout with no executable bits. The base already protects /etc/ssl/private.
  mkdir -p "$context/rootfs/etc/ssl/private"
  touch "$context/rootfs/etc/ssl/private/marker"
  find "$context/rootfs" "$context/config" -type d -exec chmod 0700 {} +
  find "$context/rootfs" "$context/config" -type f -exec chmod 0600 {} +
  BUILDX_BUILDER='' docker build --build-arg BASE_IMAGE="$base" \
    --tag "$SMOKE_OVERLAY_IMAGE" "$context"
  # A careless snippet: both directives would win over ours if Caddy sorted them.
  printf '%s\n' 'redir /health /shadowed' 'handle /code/healthz {' 'respond "shadowed"' '}' \
    > "$SMOKE_DIR/shadow.caddy"
  cid="$(docker create --label "$SMOKE_LABEL" --health-interval 1s --health-start-period 60s \
    --health-retries 1 -e WORKSPACE_BIND_ADDRESS=127.0.0.1 \
    -e WORKSPACE_CONFIG_FILE=/run/hello-config/config.env "$SMOKE_OVERLAY_IMAGE")"
  docker cp "$SMOKE_DIR/shadow.caddy" "$cid:/etc/caddy/conf.d/shadow.caddy"
  docker start "$cid" >/dev/null
  if wait_for_health "$cid"; then
    pass "overlay container is healthy"
  else
    fail "overlay container is healthy" "$(docker logs "$cid" 2>&1)"
  fi
  if docker exec "$cid" sh -ec '
    test "$(stat -c %a /etc/ssl/private)" = 700
    test -f /etc/ssl/private/marker
    for path in /etc/cont-init.d/50-hello /etc/s6-overlay/s6-rc.d/hello /etc/s6-overlay/s6-rc.d/hello/run; do
      test "$(stat -c %u:%g:%a "$path")" = 0:0:755
    done'; then
    pass "overlay scripts and new directories are usable and private directories stay private"
  else
    fail "overlay file or directory modes"
  fi
  if docker exec --user dev "$cid" sh -ec '
    git config --system --list >/dev/null
    test -r /etc/enterprise/proxy.env
    test -r /etc/enterprise/registry/.npmrc.example
    test -r /etc/ssl/certs/smoke.pem'; then
    pass "dev can read Git, proxy, registry and CA settings from a private checkout"
  else
    fail "dev cannot read the installed enterprise configuration"
  fi
  log="$(docker logs "$cid" 2>&1)"
  if awk '/cont-init: info: running .*\/50-hello$/ { if (started) exit 1; runs++ }
      /s6-rc: info: service (caddy|code-server|jupyter|hello): starting/ { started++ }
      END { exit !(runs == 1 && started == 4) }' <<< "$log"; then
    pass "startup step runs once, before every service"
  else
    fail "startup step runs once, before every service" "$log"
  fi
  if docker exec "$cid" sh -ec '. /run/workspace/app.env; test "$PAGER" = cat'; then
    pass "access reads the config file written by the startup step"
  else
    fail "access reads the config file written by the startup step"
  fi
  # The service replies with the message that the startup step wrote.
  if [ "$(docker exec "$cid" curl --noproxy '*' -fsS --max-time 5 http://127.0.0.1:8080/hello)" = "hello from the overlay" ]; then
    pass "overlay route reaches the overlay service"
  else
    fail "overlay route reaches the overlay service" "$(docker logs "$cid" 2>&1)"
  fi
  expect_status "overlay route refuses a foreign host name" 403 "$cid" \
    -H 'Host: rebound.example.com' http://127.0.0.1:8080/hello
  expect_status "overlay route refuses a cross-site change" 403 "$cid" \
    -X POST -H 'Sec-Fetch-Site: cross-site' http://127.0.0.1:8080/hello
  if docker exec "$cid" sh -euc '
    test "$(curl --noproxy "*" -fsS --max-time 5 http://127.0.0.1:8080/health)" = OK
    curl --noproxy "*" -fsS --max-time 5 http://127.0.0.1:8080/code/healthz | jq -e .status
  ' >/dev/null; then
    pass "overlay snippet cannot take over a built-in route"
  else
    fail "overlay snippet cannot take over a built-in route" "$(docker logs "$cid" 2>&1)"
  fi
  docker exec "$cid" /command/s6-svc -wD -T 10000 -d /run/service/hello
  for _ in {1..15}; do
    [ "$(docker inspect -f '{{.State.Health.Status}}' "$cid")" != unhealthy ] || break
    sleep 1
  done
  if grep -q '"Status":"unhealthy".*Health check failed: /etc/workspace-health.d/hello.sh' \
    <<< "$(docker inspect -f '{{json .State.Health}}' "$cid")"; then
    pass "stopped overlay service makes the container unhealthy"
  else
    fail "stopped overlay service makes the container unhealthy"
  fi
  docker rm -f "$cid" >/dev/null
}

test_code() {
  local img cid out
  img="$(image_for code)"
  header "Testing: code"
  check_image_labels "$img"
  for cmd in zsh git caddy code-server jq rg fd bat eza; do
    run_check "$img" "$cmd exists" command -v "$cmd"
  done
  run_check "$img" "/workspace exists" test -d /workspace
  run_check "$img" "/cache exists" test -d /cache
  run_check "$img" "dev user exists" id dev
  run_version "$img" "code-server" code-server --version

  header "Testing: code services"
  cid="$(docker run -d --label "$SMOKE_LABEL" "$img")"
  if wait_for_url "$cid" http://127.0.0.1:8080/health; then
    pass "Caddy health endpoint responding"
  else
    fail "Caddy health endpoint responding" "$(docker logs "$cid" 2>&1)"
  fi
  if wait_for_health "$cid"; then
    pass "Docker healthcheck reports healthy"
  else
    fail "Docker healthcheck reports healthy" "$(docker logs "$cid" 2>&1)"
  fi
  if out="$(docker exec "$cid" caddy fmt --diff /etc/caddy/Caddyfile 2>&1)"; then
    pass "Caddyfile is formatted"
  else
    fail "Caddyfile is formatted" "$out"
  fi
  # Without this setting, Caddy writes a request to a socket for HTTP_PROXY and adds the login of that proxy.
  if out="$(docker exec "$cid" caddy adapt --config /etc/caddy/Caddyfile 2>/dev/null | docker exec -i "$cid" jq -r '
      [.. | objects | select(.handler? == "reverse_proxy")] | if length == 0 then "no routes found" else .[] end |
      strings, (objects | select(.transport.network_proxy.from? != "none") | .upstreams[]?.dial | select(startswith("unix/")))
    ')" && [ -z "$out" ]; then
    pass "every route to a socket has network_proxy none"
  else
    fail "every route to a socket has network_proxy none" "$out"
  fi
  if docker exec "$cid" curl --noproxy '*' -fsS --max-time 5 http://127.0.0.1:8080/code/healthz &>/dev/null; then
    pass "code-server health endpoint responding"
  else
    fail "code-server health endpoint responding" "$(docker logs "$cid" 2>&1)"
  fi
  if docker exec "$cid" sh -lc "curl -fsS http://127.0.0.1:8080/ | grep -q 'Code Server'" &>/dev/null; then
    pass "static dashboard responding"
  else
    fail "static dashboard responding" "$(docker logs "$cid" 2>&1)"
  fi
  expect_status "/lab does not exist without JupyterLab" 404 "$cid" http://127.0.0.1:8080/lab
  out="$(docker exec --user dev "$cid" sh -c 'xdg-open "https://example.com/?a=1&b=2"; xdg-open "$(printf "https://example.com/\033[31m")"' 2>&1 || true)"
  if grep -qxF 'https://example.com/?a=1&b=2' <<< "$out" && ! grep -q "$(printf '\033')" <<< "$out"; then
    pass "xdg-open prints the address, but no control characters"
  else
    fail "xdg-open prints the address, but no control characters" "$out"
  fi
  if out="$(docker exec --user dev "$cid" /scripts/doctor.sh 2>&1)" && grep -q 'start a program: works' <<< "$out" &&
    grep -q 'Landlock version [1-9]' <<< "$out" && ! grep -q unknown <<< "$out"; then
    pass "the doctor finds no fault and asks the kernel about debuggers and Landlock"
  else
    fail "the doctor finds no fault and asks the kernel about debuggers and Landlock" "$out"
  fi
  test_access "$img" "$cid"
  docker rm -f "$cid" &>/dev/null || true

  test_code_auth "$img"
  test_mcp "$img"
  test_requirements "$img"
}

# The agent installs with each package manager and finds the programs. Only uv needs the network.
test_mcp_toolchains() {
  local img="$1" token=smoke-mcp-token-0123456789abcdef cid out
  header "Testing: MCP toolchains"
  cid="$(docker run -d --label "$SMOKE_LABEL" -e "MCP_TOKEN=$token" -e PASSWORD=mcp-password-0123456789 "$img")"
  wait_for_mcp "$cid" || return 0
  check_image_guides "$cid" "$token" jvm.md
  out="$(mcp_run "$cid" "$token" '
    set -e
    mkdir go npm
    (cd go && go mod init example.com/from-go && printf "package main\nfunc main() { println(\"from go\") }\n" > main.go && go install .)
    cargo init -q --name from-cargo cargo && cargo install -q --path cargo
    (cd npm && echo "{\"name\": \"from-npm\", \"version\": \"1.0.0\", \"bin\": \"main.js\"}" > package.json &&
      printf "#!/usr/bin/env node\nconsole.log(\"from npm\")\n" > main.js && npm install -g --silent .)
    uv tool install -q cowsay
    echo "class T { public static void main(String[] a) throws Exception { System.out.println(java.io.File.createTempFile(\"from\", \"java\")); } }" > T.java
    from-go; from-cargo; from-npm; cowsay -t "from uv"; java T.java
    echo finished')"
  if grep -qx finished <<< "$out"; then
    pass "the agent installs and runs programs with go, cargo, npm, uv, and java"
  else
    fail "the agent installs and runs programs with go, cargo, npm, uv, and java" "$out"
  fi
  docker rm -f "$cid" >/dev/null
}

test_jvm_build() {
  local img="$1" cid
  source "$ROOT_DIR/docker/retry-download.sh"
  header "Testing: Java/Kotlin/Gradle compatibility"
  cid="$(docker create --label "$SMOKE_LABEL" -e HOME=/home/dev --entrypoint /bin/sh "$img" -eu -c '
    chown -R dev:dev /tmp/jvm-smoke
    exec /command/s6-setuidgid dev gradle --no-daemon --console=plain -p /tmp/jvm-smoke run
  ')"
  docker cp "$ROOT_DIR/tests/fixtures/jvm" "$cid:/tmp/jvm-smoke"
  # Restart the same container so Gradle keeps dependencies it already downloaded.
  if retry_download docker start --attach "$cid"; then
    pass "Gradle compiles and runs Java/Kotlin together on the image JDK"
  else
    fail "Java/Kotlin/Gradle compatibility"
  fi
  docker rm "$cid" >/dev/null
}

test_platform() {
  local img
  img="$(image_for platform)"
  header "Testing: platform"
  check_image_labels "$img"

  run_version "$img" "uv" uv --version
  run_version "$img" "python" python --version
  run_version "$img" "ipython" ipython --version
  run_version "$img" "java" java -version
  run_version "$img" "go" go version
  run_version "$img" "rustc" rustc --version
  run_version "$img" "node" node --version
  run_version "$img" "npm" npm --version
  run_check "$img" "Python is image-owned" "test \"\$(uv python dir)\" = /opt/uv-python && test \"\$(command -v python)\" = /opt/uv-tools/bin/python"
  run_check "$img" "Python executes" "python -c 'assert 2 + 2 == 4'"
  test_jvm_build "$img"
  test_mcp_toolchains "$img"
  run_check "$img" "kubectl client dry run" "kubectl create configmap workspace-smoke --from-literal=answer=42 --dry-run=client -o json | jq -e '.data.answer == \"42\"'"
  run_check "$img" "Helm renders a chart" "helm create /tmp/helm-smoke && helm lint /tmp/helm-smoke && helm template review /tmp/helm-smoke > /tmp/helm-smoke.yaml && yq ea -e 'select(.kind == \"Deployment\")' /tmp/helm-smoke.yaml"
  run_check "$img" "DuckDB persists and queries data" "duckdb /tmp/smoke.duckdb -c 'CREATE TABLE t AS SELECT 42 AS answer;' && test \"\$(duckdb -csv -noheader /tmp/smoke.duckdb -c 'SELECT answer FROM t;')\" = 42"
  run_check "$img" "grpcurl parses service descriptors" "printf '%s\n' 'syntax = \"proto3\"; package smoke; message Message {} service Echo { rpc Ping(Message) returns (Message); }' > /tmp/smoke.proto && grpcurl -import-path /tmp -proto smoke.proto describe smoke.Echo"
  run_check "$img" "mc preserves configuration and administrative commands" '
    set -eu
    mkdir -p "$HOME/.mc"
    cat > "$HOME/.mc/config.json" <<EOF
{"version":"10","aliases":{"review":{"url":"http://127.0.0.1:9000","accessKey":"review-access","secretKey":"review-secret","api":"S3v4","path":"auto"}}}
EOF
    before=$(sha256sum "$HOME/.mc/config.json")
    mc --json alias ls review | jq -e ".status == \"success\" and .URL == \"http://127.0.0.1:9000\""
    test "$before" = "$(sha256sum "$HOME/.mc/config.json")"
    mc admin user --help >/dev/null
    mc admin policy --help >/dev/null
  '
  run_check "$img" "npm executes" "mkdir /tmp/npm-smoke && cd /tmp/npm-smoke && npm init --yes >/dev/null && node -e 'if (require(\"./package.json\").name !== \"npm-smoke\") process.exit(1)'"
  run_check "$img" "Kotlin executes" "kotlin -e 'check(2 + 2 == 4)'"
  run_check "$img" "Go runs and dev can write the module and checksum caches" '
    set -eu
    mkdir -p /cache/go/pkg/mod /cache/go/pkg/sumdb/sum.golang.org
    : > /cache/go/pkg/mod/write-test
    : >> /cache/go/pkg/sumdb/sum.golang.org/latest
    printf "package main\nfunc main() {}\n" >/tmp/main.go
    go run /tmp/main.go
  '
  run_check "$img" "Rust executes" "printf 'fn main() { assert_eq!(2 + 2, 4); }\n' >/tmp/main.rs && rustc /tmp/main.rs -o /tmp/main && /tmp/main"
  run_check "$img" "Node executes" "node -e 'if (2 + 2 !== 4) process.exit(1)'"

  for cmd in ruff mypy kotlin gradle cargo cc fnm kubectl helm k9s stern kubectx kubens xh grpcurl oha ganda gron lazygit delta gh just duckdb yq psql redis-cli kcat websocat mlr rsync s5cmd mc ldb sst_dump datamash pv parallel gawk; do
    run_check "$img" "$cmd exists" command -v "$cmd"
  done
}

test_full() {
  local img cid token=smoke-mcp-token-0123456789abcdef
  img="$(image_for full)"
  header "Testing: full"
  check_image_labels "$img"
  test_jupyter_proxy "$img"
  cid="$(docker run -d --label "$SMOKE_LABEL" --network none -e "MCP_TOKEN=$token" -e PASSWORD=mcp-password-0123456789 "$img")"
  if wait_for_mcp "$cid"; then
    check_image_guides "$cid" "$token" "gdb.md jvm.md"
    check_mcp_guide "$cid" "$token" jvm.md
    check_mcp_guide "$cid" "$token" gdb.md
    docker rm -f "$cid" >/dev/null
  fi
  run_check "$img" "dev can fetch a verified Go module with the default caches" '
    set -eux
    cd "$(mktemp -d)"
    go mod init example.com/x
    test "$(go env GOPATH)" = /cache/go
    test "$(go env GOMODCACHE)" = /cache/go/pkg/mod
    test "$(go env GOSUMDB)" = sum.golang.org
    timeout 90s go get golang.org/x/text@v0.21.0
    latest=/cache/go/pkg/sumdb/sum.golang.org/latest
    test -s "$latest"
    test -w "$latest"
  '
  run_version "$img" "Trivy" trivy --version
  run_check "$img" "Hyperfine executes and exports JSON v2" "hyperfine --runs 2 --export-json /tmp/hyperfine.json true && jq -e '.schema_version == 2 and (.results[0].measurements | length) == 2 and .results[0].summary.time_wall_clock.count == 2' /tmp/hyperfine.json"

  for cmd in jupyter-lab gdb strace ltrace valgrind tcpdump sqlite3 trivy gitleaks hyperfine; do
    run_check "$img" "$cmd exists" command -v "$cmd"
  done

  # timeout ends an strace that could attach, with status 124.
  run_check "$img" "the doctor and strace agree on what debuggers can do" '
    denied="Operation not permitted"
    if strace -o /dev/null true; then start=works; else start=$denied; fi
    sleep 20 & timeout 2 strace -o /dev/null -p $!
    if [ $? = 124 ]; then attach=works; else attach=$denied; fi
    /scripts/doctor.sh > /tmp/doctor
    cat /tmp/doctor
    grep -q "start a program: $start" /tmp/doctor && grep -q "already run: $attach" /tmp/doctor'

  SMOKE_HOME_VOLUME="$(docker volume create --label "$SMOKE_LABEL")"
  docker run --rm --label "$SMOKE_LABEL" \
    --mount "type=volume,src=${SMOKE_HOME_VOLUME},dst=/home/dev,volume-nocopy" \
    --entrypoint /bin/sh "$img" -c 'chown 1000:1000 /home/dev && touch /home/dev/existing-home' >/dev/null

  run_home_check "$img" "Existing home remains intact" test -f /home/dev/existing-home
  run_home_check "$img" "Python survives an existing home" "python -c 'assert 2 + 2 == 4' && test \"\$(uv python dir)\" = /opt/uv-python"
  run_home_check "$img" "JupyterLab survives an existing home" jupyter-lab --version
  run_home_check "$img" "Jupyter kernels registered" "/opt/uv-tools/jupyterlab/bin/jupyter kernelspec list --json | jq -e '.kernelspecs | has(\"python3\") and has(\"bash\") and has(\"rust\") and has(\"gonb\") and has(\"kotlin\")'"
  run_home_check "$img" "Bash/Kotlin kernel modules import" "/opt/uv-tools/jupyterlab/bin/python -c 'import bash_kernel, run_kotlin_kernel'"
  run_home_check "$img" "Rust kernel exists" command -v evcxr_jupyter
  run_home_check "$img" "Go kernel exists" command -v gonb
  run_version "$img" "gopls" gopls version
  run_home_check "$img" "Go kernel helpers exist" "command -v goimports && command -v gopls"
  run_home_check "$img" "Python kernel executes" "/opt/uv-tools/jupyterlab/bin/python -c 'import json; json.dump({\"cells\":[{\"cell_type\":\"code\",\"execution_count\":None,\"id\":\"python-smoke\",\"metadata\":{},\"outputs\":[],\"source\":[\"assert 2 + 2 == 4\\n\"]}],\"metadata\":{\"kernelspec\":{\"display_name\":\"Python 3\",\"language\":\"python\",\"name\":\"python3\"}},\"nbformat\":4,\"nbformat_minor\":5}, open(\"/tmp/python-smoke.ipynb\", \"w\"))' && /opt/uv-tools/jupyterlab/bin/jupyter execute /tmp/python-smoke.ipynb"
  run_home_check "$img" "Bash kernel executes" "/opt/uv-tools/jupyterlab/bin/python -c 'import json; json.dump({\"cells\":[{\"cell_type\":\"code\",\"execution_count\":None,\"id\":\"bash-smoke\",\"metadata\":{},\"outputs\":[],\"source\":[\"test \$((2 + 2)) -eq 4\\n\"]}],\"metadata\":{\"kernelspec\":{\"display_name\":\"Bash\",\"language\":\"bash\",\"name\":\"bash\"}},\"nbformat\":4,\"nbformat_minor\":5}, open(\"/tmp/bash-smoke.ipynb\", \"w\"))' && /opt/uv-tools/jupyterlab/bin/jupyter execute /tmp/bash-smoke.ipynb"
  run_home_check "$img" "Rust kernel executes" "/opt/uv-tools/jupyterlab/bin/python -c 'import json; json.dump({\"cells\":[{\"cell_type\":\"code\",\"execution_count\":None,\"id\":\"rust-smoke\",\"metadata\":{},\"outputs\":[],\"source\":[\"assert_eq!(2 + 2, 4);\\n\"]}],\"metadata\":{\"kernelspec\":{\"display_name\":\"Rust\",\"language\":\"rust\",\"name\":\"rust\"}},\"nbformat\":4,\"nbformat_minor\":5}, open(\"/tmp/rust-smoke.ipynb\", \"w\"))' && /opt/uv-tools/jupyterlab/bin/jupyter execute /tmp/rust-smoke.ipynb"
  run_home_check "$img" "Go kernel executes" "/opt/uv-tools/jupyterlab/bin/python -c 'import json; json.dump({\"cells\":[{\"cell_type\":\"code\",\"execution_count\":None,\"id\":\"gonb-smoke\",\"metadata\":{},\"outputs\":[],\"source\":[\"%%\\n\",\"fmt.Println(2 + 2)\\n\"]}],\"metadata\":{\"kernelspec\":{\"display_name\":\"Go (gonb)\",\"language\":\"go\",\"name\":\"gonb\"}},\"nbformat\":4,\"nbformat_minor\":5}, open(\"/tmp/gonb-smoke.ipynb\", \"w\"))' && /opt/uv-tools/jupyterlab/bin/jupyter execute /tmp/gonb-smoke.ipynb"
  run_home_check "$img" "Kotlin kernel executes" "/opt/uv-tools/jupyterlab/bin/python -c 'import json; json.dump({\"cells\":[{\"cell_type\":\"code\",\"execution_count\":None,\"id\":\"kotlin-smoke\",\"metadata\":{},\"outputs\":[],\"source\":[\"check(2 + 2 == 4)\\n\"]}],\"metadata\":{\"kernelspec\":{\"display_name\":\"Kotlin\",\"language\":\"kotlin\",\"name\":\"kotlin\"}},\"nbformat\":4,\"nbformat_minor\":5}, open(\"/tmp/kotlin-smoke.ipynb\", \"w\"))' && /opt/uv-tools/jupyterlab/bin/jupyter execute /tmp/kotlin-smoke.ipynb"

  test_jupyter_auth "$img"
}

cleanup() {
  local status=$? containers volumes
  trap - EXIT
  trap '' HUP INT TERM
  containers="$(docker ps -aq --filter "label=$SMOKE_LABEL")" || status=1
  for container in $containers; do
    if [ "$status" -ne 0 ]; then show_output <<< "$(docker logs "$container" 2>&1)" >&2; fi
    docker rm -f "$container" >/dev/null || status=1
  done
  volumes="$(docker volume ls -q --filter "label=$SMOKE_LABEL")" || status=1
  for volume in $volumes; do docker volume rm "$volume" >/dev/null || status=1; done
  for image in "$SMOKE_ENTERPRISE_IMAGE" "$SMOKE_OVERLAY_IMAGE"; do
    if [ -n "$image" ] && docker image inspect "$image" >/dev/null 2>&1; then
      docker image rm --no-prune "$image" >/dev/null || status=1
    fi
  done
  rm -rf "$SMOKE_DIR"
  exit "$status"
}

BUILD_IMAGES=true
if [ "${1:-}" = --no-build ]; then
  BUILD_IMAGES=false
  shift
fi
FLAVORS=("${@:-code}")
[[ "${FLAVORS[0]}" == all ]] && FLAVORS=(code platform full)
for flavor in "${FLAVORS[@]}"; do
  case "$flavor" in
    code | platform | full) ;;
    *) echo "Unsupported flavor: $flavor" >&2; exit 1 ;;
  esac
done

SMOKE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/workspace-smoke.XXXXXXXXXX")"
SMOKE_LABEL="workspace.smoke=${SMOKE_DIR##*/}"
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

if [ "$BUILD_IMAGES" = true ]; then
  # A missing linker argument would still pass the overlay's version check with dev.
  if [ "${WORKSPACE_IMAGE_VERSION:-dev}" = dev ]; then export WORKSPACE_IMAGE_VERSION=0.0.0-smoke; fi
  build_flavors "${FLAVORS[@]}"
else
  for flavor in "${FLAVORS[@]}"; do docker image inspect "$(image_for "$flavor")" >/dev/null; done
fi

for flavor in "${FLAVORS[@]}"; do
  test_shells "$(image_for "$flavor")"
  case "$flavor" in
    code) test_code ;;
    platform) test_platform ;;
    full) test_full ;;
    *) echo "Unsupported flavor: $flavor" >&2; exit 1 ;;
  esac
done

# All flavors share the runtime layer; full also exercises Jupyter when available.
lifecycle_flavor="${FLAVORS[0]}"
for flavor in "${FLAVORS[@]}"; do
  if [ "$flavor" = full ]; then lifecycle_flavor=full; fi
done
if bash "$SCRIPT_DIR/test-lifecycle.sh" "$(image_for "$lifecycle_flavor")"; then
  pass "$lifecycle_flavor service lifecycle"
else
  fail "$lifecycle_flavor service lifecycle"
fi

test_enterprise_proxy "$(image_for "$lifecycle_flavor")"
test_overlay_hooks "$(image_for "$lifecycle_flavor")"

header "Results"
echo -e "  ${GREEN}${PASS} passed${NC}, ${RED}${FAIL} failed${NC}"
[ "$FAIL" -eq 0 ]
