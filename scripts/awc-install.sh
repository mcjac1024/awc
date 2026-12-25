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

AWC_RELEASE_BASE="${AWC_RELEASE_BASE:-https://github.com/mcj1024/awc/releases/download}"
AWC_VERSION="${AWC_VERSION:-v0.5.0}"
AWC_ROOT="${AWC_ROOT:-${AUTOWONDER_MANAGED_ROOT:-$HOME/.awc}}"

server_url=""
while [ $# -gt 0 ]; do
  case "$1" in
    --server-url) server_url="${2:-}"; shift 2 ;;
    --server-url=*) server_url="${1#*=}"; shift ;;
    --version) AWC_VERSION="${2:-}"; shift 2 ;;
    --version=*) AWC_VERSION="${1#*=}"; shift ;;
    --root) AWC_ROOT="${2:-}"; shift 2 ;;
    --root=*) AWC_ROOT="${1#*=}"; shift ;;
    *) echo "awc-install: unknown argument $1" >&2; exit 64 ;;
  esac
done
[ -n "$server_url" ] || { echo "awc-install: --server-url is required" >&2; exit 64; }

ticket=$(cat)
[ -n "$ticket" ] || { echo "awc-install: registration ticket expected on stdin" >&2; exit 64; }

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

curl --fail --silent --show-error --location --output "$work/$asset" "$base/$asset"
curl --fail --silent --show-error --location --output "$work/SHA256SUMS" "$base/SHA256SUMS"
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
ln -sfn "$release/awc" "$AWC_ROOT/bin/awc"

echo "awc-install: enrolled binary at $release/awc; starting managed runtime" >&2
printf '%s\n' "$ticket" | "$AWC_ROOT/bin/awc" runtime enroll \
  --bootstrap-url "$server_url" --ticket-stdin
