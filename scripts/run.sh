#!/usr/bin/env bash
# Launch the full Mach IDE stack (Go Engine Daemon + Flutter Desktop UI) in one command.
#
# Usage:
#   ./scripts/run.sh [workspace_dir]
#   ./scripts/run.sh --smoke [workspace_dir]   # Verify build, daemon RPC ping & toolchain, then exit
#   ./scripts/run.sh --help

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SMOKE_ONLY=0
RUN_MODE="debug" # debug | release
RENDERER_MODE="${MACH_RENDERER:-auto}" # auto | software | opengl
WORKSPACE_ARG=""

for arg in "$@"; do
  case "$arg" in
    -h|--help)
      cat <<'EOF'
Usage: ./scripts/run.sh [options] [workspace_dir]

Builds the CGO_ENABLED=0 Mach Engine CLI/daemon, starts `machd` on a private
0600 Unix domain socket with a per-session bearer token, and launches the
Flutter Desktop shell connected to it. When the desktop window exits (or on
Ctrl+C), `machd` and its socket are cleaned up automatically.

Options:
  --release     Build and run the AOT release desktop binary (much faster
                frame times and resize responsiveness than debug mode).
  --software    Force Flutter Linux software compositor (FLUTTER_LINUX_RENDERER=software),
                avoiding OpenGL FBO resize timeouts on tiling WMs (i3/sway).
  --opengl      Force Flutter Linux OpenGL compositor (overrides tiling WM auto-fallback).
  --smoke       Build mach-cli, start machd, verify authenticated Unix-socket
                RPC (`session.ping`), check Flutter toolchain, then exit.
  -h, --help    Show this help message.

Environment overrides:
  FLUTTER_BIN           Explicit path to the `flutter` executable
  FLUTTER_ROOT          Flutter SDK root directory
  MACH_FLUTTER_DEVICE   Flutter device id (default: auto-detected linux/macos/windows)
  MACH_ZOOM             UI zoom scale factor (default: 1.35; override e.g. 1.5 or 1.25)
  MACH_RENDERER         Linux renderer: auto (default), software, or opengl
  MACH_SOCKET           Explicit Unix domain socket path
  MACH_TOKEN            Explicit bearer token (default: random per-session token)
EOF
      exit 0
      ;;
    --smoke)
      SMOKE_ONLY=1
      ;;
    --release)
      RUN_MODE="release"
      ;;
    --software)
      RENDERER_MODE="software"
      ;;
    --opengl)
      RENDERER_MODE="opengl"
      ;;
    -*)
      echo "mach run: unknown option: $arg (try --help)" >&2
      exit 2
      ;;
    *)
      if [[ -n "$WORKSPACE_ARG" ]]; then
        echo "mach run: unexpected extra argument: $arg" >&2
        exit 2
      fi
      WORKSPACE_ARG="$arg"
      ;;
  esac
done

WORKSPACE_DIR=""
if [[ -n "$WORKSPACE_ARG" ]]; then
  WORKSPACE_DIR="$(cd "$WORKSPACE_ARG" && pwd)"
fi

resolve_flutter() {
  if [[ -n "${FLUTTER_BIN:-}" && -x "$FLUTTER_BIN" ]]; then
    echo "$FLUTTER_BIN"
    return 0
  fi
  if command -v flutter >/dev/null 2>&1; then
    command -v flutter
    return 0
  fi
  if [[ -n "${FLUTTER_ROOT:-}" && -x "$FLUTTER_ROOT/bin/flutter" ]]; then
    echo "$FLUTTER_ROOT/bin/flutter"
    return 0
  fi
  for candidate in "$HOME/dev/tools/flutter/bin/flutter" "$HOME/flutter/bin/flutter"; do
    if [[ -x "$candidate" ]]; then
      echo "$candidate"
      return 0
    fi
  done
  return 1
}

detect_device() {
  if [[ -n "${MACH_FLUTTER_DEVICE:-}" ]]; then
    echo "$MACH_FLUTTER_DEVICE"
    return 0
  fi
  case "$(uname -s)" in
    Linux*)  echo "linux" ;;
    Darwin*) echo "macos" ;;
    MINGW*|MSYS*|CYGWIN*) echo "windows" ;;
    *)       echo "linux" ;;
  esac
}

generate_token() {
  if [[ -n "${MACH_TOKEN:-}" ]]; then
    echo "$MACH_TOKEN"
    return 0
  fi
  if command -v od >/dev/null 2>&1 && [[ -r /dev/urandom ]]; then
    od -An -tx1 -N16 /dev/urandom | tr -d ' \n'
  else
    printf 'mach-%s-%s' "$$" "$(date +%s)"
  fi
}

FLUTTER="$(resolve_flutter || true)"
if [[ -z "$FLUTTER" ]]; then
  echo "mach run: could not find 'flutter' (set FLUTTER_BIN or FLUTTER_ROOT)" >&2
  exit 1
fi

if ! command -v go >/dev/null 2>&1; then
  echo "mach run: could not find 'go' on PATH" >&2
  exit 1
fi

DEVICE="$(detect_device)"
RUNTIME_BASE="${XDG_RUNTIME_DIR:-/tmp}/mach"
mkdir -p "$RUNTIME_BASE" "$REPO_ROOT/.mach/bin"
chmod 700 "$RUNTIME_BASE" 2>/dev/null || true

MACH_SOCKET="${MACH_SOCKET:-$RUNTIME_BASE/machd-$$.sock}"
MACH_TOKEN="$(generate_token)"
MACH_CLI_BIN="$REPO_ROOT/.mach/bin/mach-cli"
DAEMON_PID=""

cleanup() {
  if [[ -n "$DAEMON_PID" ]] && kill -0 "$DAEMON_PID" 2>/dev/null; then
    kill "$DAEMON_PID" 2>/dev/null || true
    wait "$DAEMON_PID" 2>/dev/null || true
  fi
  rm -f "$MACH_SOCKET"
}
trap cleanup EXIT INT TERM

echo "==> Building Mach Engine (CGO_ENABLED=0)..."
(cd "$REPO_ROOT" && CGO_ENABLED=0 go build -o "$MACH_CLI_BIN" ./cmd/mach-cli)

echo "==> Starting Mach Engine Daemon (unix://$MACH_SOCKET)..."
"$MACH_CLI_BIN" serve --socket "$MACH_SOCKET" --token "$MACH_TOKEN" &
DAEMON_PID=$!

for _ in $(seq 1 50); do
  if [[ -S "$MACH_SOCKET" ]]; then
    break
  fi
  if ! kill -0 "$DAEMON_PID" 2>/dev/null; then
    echo "mach run: machd exited unexpectedly during startup" >&2
    exit 1
  fi
  sleep 0.1
done

if [[ ! -S "$MACH_SOCKET" ]]; then
  echo "mach run: timed out waiting for daemon socket $MACH_SOCKET" >&2
  exit 1
fi

if [[ "$SMOKE_ONLY" -eq 1 ]]; then
  echo "==> Verifying authenticated Unix-socket RPC (session.ping)..."
  python3 - "$MACH_SOCKET" "$MACH_TOKEN" <<'PY'
import json, socket, sys
sock_path, token = sys.argv[1], sys.argv[2]
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.settimeout(2.0)
s.connect(sock_path)
req = {"jsonrpc": "2.0", "id": 1, "method": "session.ping", "token": token}
s.sendall((json.dumps(req) + "\n").encode())
line = s.makefile("r").readline()
s.close()
resp = json.loads(line)
assert resp.get("error") is None, f"RPC error: {resp}"
assert resp["result"]["status"] == "ok", f"unexpected ping result: {resp}"
print("mach run --smoke: OK", resp["result"])
PY
  exit 0
fi

is_linux_tiling_wm() {
  [[ -n "${I3SOCK:-}" || -n "${SWAYSOCK:-}" || -n "${HYPRLAND_INSTANCE_SIGNATURE:-}" ]] && return 0
  local wm_hint
  wm_hint="$(printf '%s %s' "${XDG_CURRENT_DESKTOP:-}" "${DESKTOP_SESSION:-}" | tr '[:upper:]' '[:lower:]')"
  case "$wm_hint" in
    *i3*|*sway*|*hyprland*|*bspwm*|*dwm*|*xmonad*|*awesome*|*qtile*) return 0 ;;
  esac
  return 1
}

EFFECTIVE_RENDERER="$RENDERER_MODE"
if [[ "$DEVICE" == "linux" ]]; then
  if [[ "$RENDERER_MODE" == "auto" ]]; then
    if is_linux_tiling_wm; then
      EFFECTIVE_RENDERER="software"
    else
      EFFECTIVE_RENDERER="opengl"
    fi
  fi
  if [[ "$EFFECTIVE_RENDERER" == "software" ]]; then
    export FLUTTER_LINUX_RENDERER="software"
  else
    unset FLUTTER_LINUX_RENDERER 2>/dev/null || true
  fi
fi

if [[ -n "$WORKSPACE_DIR" ]]; then
  echo "==> Launching Mach Desktop ($DEVICE, mode=$RUN_MODE, renderer=$EFFECTIVE_RENDERER) for workspace: $WORKSPACE_DIR (zoom=${MACH_ZOOM:-1.35})"
  export MACH_WORKSPACE="$WORKSPACE_DIR"
else
  echo "==> Launching Mach Desktop ($DEVICE, mode=$RUN_MODE, renderer=$EFFECTIVE_RENDERER) (reopening last project, fallback: $REPO_ROOT, zoom=${MACH_ZOOM:-1.35})"
  unset MACH_WORKSPACE 2>/dev/null || true
fi
export MACH_DEFAULT_WORKSPACE="$REPO_ROOT"
export MACH_SOCKET
export MACH_TOKEN
export MACH_ZOOM="${MACH_ZOOM:-1.35}"
export MACH_CLI_BIN

cd "$REPO_ROOT/apps/mach_desktop"
if [[ "$RUN_MODE" == "release" && "$DEVICE" == "linux" ]]; then
  "$FLUTTER" build linux --release
  ./build/linux/x64/release/bundle/mach_desktop
else
  "$FLUTTER" run -d "$DEVICE"
fi
