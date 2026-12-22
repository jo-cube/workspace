#!/bin/bash
set -euo pipefail

# doctor.sh — workspace health checks
# Run inside the container or against a running compose service.

# The tools live in directories that dev can write to, so root must not run them.
if [ "$EUID" -eq 0 ]; then
  exec /command/s6-setuidgid dev /usr/bin/env HOME=/home/dev USER=dev /bin/bash "$0"
fi

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
NC='\033[0m'

PASS=0
FAIL=0
WARN=0

pass() { echo -e "${GREEN}✓${NC} $1"; ((PASS += 1)); }
fail() { echo -e "${RED}✗${NC} $1"; ((FAIL += 1)); }
warn() { echo -e "${YELLOW}!${NC} $1"; ((WARN += 1)); }
info() { echo "i $1"; }

check_cmd() {
  if command -v "$1" &>/dev/null; then
    pass "$1 found"
  else
    fail "$1 not found"
  fi
}

check_service() {
  local url="$1" name="$2"
  if curl --noproxy '*' -fsS --max-time 3 "$url" &>/dev/null; then
    pass "$name responding"
  else
    fail "$name not responding"
  fi
}

# Make a system call and print its result or error. Every image has perl, most have no debugger.
kernel() {
  perl -e '($call, @args) = map { $_ + 0 } @ARGV; $r = syscall($call, @args); print $r < 0 ? "$!" : $r' "$@" 2>/dev/null || true
}

verdict() {
  case "$1" in 0) echo works ;; '') echo "unknown, could not try" ;; *) echo "$1" ;; esac
}

# The platform decides these. They inform and never count as a failure.
platform_limits() {
  local docs=https://github.com/jo-cube/workspace/blob/main/docs
  local ptrace='' start='' attach='' scope capability=unknown landlock
  case "$(uname -m)" in x86_64) ptrace=101 ;; aarch64) ptrace=117 ;; esac
  if [ -n "$ptrace" ]; then
    start="$(kernel "$ptrace" 0 0 0 0)"             # PTRACE_TRACEME: a program that its debugger starts
    attach="$(kernel "$ptrace" $((0x4206)) $$ 0 0)" # PTRACE_SEIZE: this script, which was already running
  fi
  info "Debuggers such as strace and gdb, tried with the system call they use:"
  echo "    start a program: $(verdict "$start")"
  echo "    attach to a program you already run: $(verdict "$attach")"
  if [ "$start $attach" != "0 0" ]; then
    scope="$(cat /proc/sys/kernel/yama/ptrace_scope 2>/dev/null)" || scope=unknown
    if [[ "$(cat /proc/self/status 2>/dev/null)" =~ CapBnd:[[:space:]]*([0-9a-f]+) ]]; then
      if ((16#${BASH_REMATCH[1]} >> 19 & 1)); then capability="open to sudo"; else capability="missing, even for sudo"; fi
    fi
    echo "    only read: ptrace_scope $scope, capability SYS_PTRACE $capability"
    echo "    what to do: $docs/tools.md#if-a-debugger-is-refused"
  fi

  landlock="$(kernel 444 0 0 1)" # landlock_create_ruleset, which only returns the version
  case "$landlock" in
    '') info "Landlock: unknown, could not ask the kernel" ;;
    *[!0-9]*) info "Landlock: $landlock. MCP needs it and stays off" ;;
    1 | 2)
      info "Landlock version $landlock: some programs of an agent over MCP fail. Yours are not affected"
      echo "    what to do: $docs/mcp.md#older-kernels"
      ;;
    *) info "Landlock version $landlock: the limits of older kernels on an agent over MCP don't apply" ;;
  esac
}

echo "=== Workspace Doctor ==="
echo ""

echo "--- Core tools ---"
for cmd in bash zsh tmux nvim git curl jq rg fd fzf bat eza zoxide starship; do
  check_cmd "$cmd"
done

echo ""
echo "--- Services ---"
check_cmd caddy
[ "${ENABLE_CODE:-false}" = "true" ] && check_cmd code-server

echo ""
echo "--- Runtime (if present) ---"
command -v uv &>/dev/null && pass "uv $(uv --version 2>&1 | cut -d' ' -f2)" || warn "uv not installed"
command -v ipython &>/dev/null && pass "ipython $(ipython --version 2>&1)" || warn "ipython not installed"
if command -v python3 &>/dev/null; then
  pass "python3 $(python3 --version 2>&1 | cut -d' ' -f2)"
else
  warn "python not installed"
fi
command -v java &>/dev/null && pass "java $(java -version 2>&1 | head -1 | cut -d'"' -f2)" || warn "java not installed"
command -v go &>/dev/null && pass "go $(go version | cut -d' ' -f3)" || warn "go not installed"
command -v rustc &>/dev/null && pass "rustc $(rustc --version | cut -d' ' -f2)" || warn "rust not installed"

# fnm-managed Node requires shell integration — check both PATH and fnm
if command -v node &>/dev/null; then
  pass "node $(node --version)"
elif [ -d /opt/fnm ] && /opt/fnm/fnm list &>/dev/null; then
  warn "node installed via fnm but not in PATH (use interactive shell)"
else
  warn "node not installed"
fi

echo ""
echo "--- Platform tools (if present) ---"
for cmd in kubectl helm k9s stern kubectx gh lazygit delta just yq duckdb kcat websocat mlr rsync s5cmd mc ldb sst_dump datamash pv parallel gawk; do
  command -v "$cmd" &>/dev/null && pass "$cmd found" || true
done

echo ""
echo "--- Network ---"
check_service "http://127.0.0.1:8080/health" "Caddy proxy"
[ "${ENABLE_CODE:-false}" = "true" ] && check_service "http://127.0.0.1:8080/code/healthz" "code-server"
[ "${ENABLE_JUPYTER:-false}" = "true" ] && check_service "http://127.0.0.1:8080/lab" "JupyterLab"

echo ""
echo "--- Filesystem ---"
[ -d /workspace ] && pass "/workspace exists" || fail "/workspace missing"
[ -d /cache ] && pass "/cache exists" || fail "/cache missing"
test -w /workspace && pass "/workspace writable by dev" || fail "/workspace not writable by dev"
test -w /home/dev && pass "/home/dev writable by dev" || fail "/home/dev not writable by dev"
test -w /cache && pass "/cache writable by dev" || fail "/cache not writable by dev"

echo ""
echo "--- Platform limits (not faults of the workspace) ---"
platform_limits

echo ""
echo "=== Results: ${PASS} passed, ${FAIL} failed, ${WARN} warnings ==="

[ "$FAIL" -eq 0 ] && exit 0 || exit 1
