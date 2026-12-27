#!/usr/bin/env bash
# awc installer — the launcher the AutoWonder platform hands to a machine.
#
# The platform's bootstrap command pipes a one-shot registration ticket into
# this script on stdin, so nothing secret ever appears in a process list or in
# shell history:
#
#   printf '%s\n' "<ticket>" | sh -c "$(curl -fsSL <platform>/launcher.sh)" -- --server-url <platform>
#
# It installs one immutable awc release under ~/.awc, points ~/.awc/bin/awc at
# it, and then hands control to `awc runtime enroll`, which owns supervision.
set -euo pipefail
umask 077

# Artifacts default to the platform that issued the ticket: one host, one origin.
AWC_RELEASE_BASE="${AWC_RELEASE_BASE:-}"
AWC_VERSION="${AWC_VERSION:-v0.5.0}"
# One shared root by default; AWC_INSTANCE_ID keeps each instance's state apart
# inside it. The platform's AUTOWONDER_MANAGED_ROOT belongs to the npm client and
# is deliberately ignored here.
AWC_ROOT="${AWC_ROOT:-$HOME/.awc}"
export AWC_ROOT

server_url=""
token_flag=""
while [ $# -gt 0 ]; do
  case "$1" in
    --server-url) server_url="${2:-}"; shift 2 ;;
    --server-url=*) server_url="${1#*=}"; shift ;;
    --version) AWC_VERSION="${2:-}"; shift 2 ;;
    --version=*) AWC_VERSION="${1#*=}"; shift ;;
    --instance) AWC_INSTANCE_ID="${2:-}"; shift 2 ;;
    --instance=*) AWC_INSTANCE_ID="${1#*=}"; shift ;;
    --token) token_flag="${2:-}"; shift 2 ;;
    --token=*) token_flag="${1#*=}"; shift ;;
    --root) AWC_ROOT="${2:-}"; shift 2 ;;
    --root=*) AWC_ROOT="${1#*=}"; shift ;;
    *) echo "awc-install: unknown argument $1" >&2; exit 64 ;;
  esac
done
[ -n "$server_url" ] || { echo "awc-install: --server-url is required" >&2; exit 64; }
AWC_RELEASE_BASE="${AWC_RELEASE_BASE:-${server_url%/}/launcher}"

# One-shot registration ticket: --token lets the command stay a single
# `curl … | bash` line, stdin keeps it out of the process list. Prefer stdin
# whenever the caller can pipe it.
if [ -n "$token_flag" ]; then
  ticket="$token_flag"
else
  ticket=$(cat)
fi
[ -n "$ticket" ] || { echo "awc-install: registration ticket expected on stdin or --token" >&2; exit 64; }

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) echo "awc-install: unsupported operating system" >&2; exit 64 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "awc-install: unsupported architecture" >&2; exit 64 ;;
esac

asset="awc-${os}-${arch}.tar.gz"
base="${AWC_RELEASE_BASE}/${AWC_VERSION}"

echo "awc-install: installing ${AWC_VERSION} (${os}/${arch}) into ${AWC_ROOT}" >&2
mkdir -p "$AWC_ROOT/bin" "$AWC_ROOT/releases" "$AWC_ROOT/logs"
work=$(mktemp -d "${TMPDIR:-/tmp}/awc-install.XXXXXXXX")
trap 'rm -rf "$work"' EXIT

curl --fail --silent --show-error --location --connect-timeout 10 --max-time 300 \
  --output "$work/$asset" "$base/$asset"
curl --fail --silent --show-error --location --connect-timeout 10 --max-time 60 \
  --output "$work/SHA256SUMS" "$base/SHA256SUMS"
expected=$(awk -v a="$asset" '$2 == a || $2 == "*" a {print $1}' "$work/SHA256SUMS" | head -n 1)
[ -n "$expected" ] || { echo "awc-install: checksum for $asset not published" >&2; exit 65; }
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$work/$asset" | awk '{print $1}')
else
  actual=$(shasum -a 256 "$work/$asset" | awk '{print $1}')
fi
[ "$actual" = "$expected" ] || { echo "awc-install: checksum mismatch for $asset" >&2; exit 65; }

tar -xzf "$work/$asset" -C "$work"
[ -f "$work/awc" ] || { echo "awc-install: $asset does not contain awc" >&2; exit 65; }
release="$AWC_ROOT/releases/${AWC_VERSION}-${os}-${arch}"
mkdir -p "$release"
install -m 700 "$work/awc" "$release/awc"
# Keep macOS permission grants attached across upgrades when a local identity exists.
if [ "$(uname -s)" = "Darwin" ] && [ -x "$(dirname "$0")/awc-sign-macos.sh" ]; then
  "$(dirname "$0")/awc-sign-macos.sh" "$release/awc" || true
fi
ln -sfn "$release/awc" "$AWC_ROOT/bin/awc"

# Put the launcher on PATH once, so `awc status` works in a new shell.
if [ -d "$HOME/.local/bin" ] || mkdir -p "$HOME/.local/bin" 2>/dev/null; then
  ln -sfn "$AWC_ROOT/bin/awc" "$HOME/.local/bin/awc" 2>/dev/null || true
  case ":$PATH:" in
    *":$HOME/.local/bin:"*) ;;
    *) echo "awc-install: add \$HOME/.local/bin to PATH to run 'awc' directly" >&2 ;;
  esac
fi

# --instance is parsed above, so the export has to happen here or every
# instance would share one credential directory and collide.
if [ -n "${AWC_INSTANCE_ID:-}" ]; then export AWC_INSTANCE_ID; fi

echo "awc-install: enrolled binary at $release/awc" >&2

# Enroll once in the foreground so the manager credential is persisted, then hand
# long-lived supervision to launchd/systemd: closing this terminal must not stop
# the runtime, and Ctrl-C must not either.
if ! printf '%s\n' "$ticket" | "$AWC_ROOT/bin/awc" runtime enroll \
    --bootstrap-url "$server_url" --ticket-stdin --once; then
  echo "awc-install: enrollment failed; nothing was left running" >&2
  exit 70
fi

"$AWC_ROOT/bin/awc" service install --instance "$AWC_INSTANCE_ID" --server-url "$server_url" >&2
echo "awc-install: detached; 'awc status', 'awc logs -f', 'awc service stop' control it" >&2
