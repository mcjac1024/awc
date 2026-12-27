#!/usr/bin/env bash
# Sign an awc binary with the machine's persistent local identity.
#
# macOS records App Management permission per code signature. An ad-hoc signed Go
# binary changes its cdhash on every build, so every upgrade re-prompts and stacks
# another "awc" entry in System Settings. Signing with one long-lived self-signed
# certificate gives a stable designated requirement
#   identifier "com.autowonder.awc" and certificate leaf = H"<sha1>"
# so the existing grant survives upgrades.
#
# The identity is local-only and never leaves the machine. Create it once with
# scripts/awc-sign-identity.sh, then sign upgrades with this script.
set -euo pipefail

binary="${1:-}"
[ -n "$binary" ] || { echo "usage: awc-sign-macos.sh <binary>" >&2; exit 64; }
[ "$(uname -s)" = "Darwin" ] || exit 0

root="${AWC_ROOT:-$HOME/.awc}/signing"
keychain="$root/awc-sign.keychain-db"
password_file="$root/keychain.password"
identity="${AWC_SIGN_IDENTITY:-awc-local-codesign}"

# No local identity: keep the release's ad-hoc signature instead of failing installs.
[ -f "$keychain" ] || exit 0

if [ -f "$password_file" ]; then
  security unlock-keychain -p "$(cat "$password_file")" "$keychain"
fi
codesign --sign "$identity" --identifier com.autowonder.awc \
  --keychain "$keychain" --force "$binary"
