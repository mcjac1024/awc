#!/usr/bin/env bash
# One-time setup of the persistent local codesigning identity used by awc-sign-macos.sh.
#
# Everything lives under ~/.awc/signing (mode 0600). The certificate is self-signed and
# only makes macOS permission grants stable across upgrades; it is not a Developer ID and
# does not make the binary notarized.
set -euo pipefail
umask 077

[ "$(uname -s)" = "Darwin" ] || { echo "awc-sign-identity: macOS only" >&2; exit 64; }
root="${AWC_ROOT:-$HOME/.awc}/signing"
mkdir -p "$root"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

cat > "$work/cert.cnf" <<'EOF'
[ req ]
distinguished_name = dn
x509_extensions = ext
prompt = no
[ dn ]
CN = awc-local-codesign
[ ext ]
keyUsage = critical,digitalSignature
extendedKeyUsage = critical,codeSigning
EOF

openssl req -x509 -newkey rsa:2048 -nodes -keyout "$work/key.pem" -out "$work/cert.pem" \
  -days 3650 -config "$work/cert.cnf" 2>/dev/null
# macOS's importer rejects OpenSSL 3's default PKCS#12 algorithms; legacy encoding works.
openssl pkcs12 -export -legacy -out "$root/awc-local-codesign.p12" \
  -inkey "$work/key.pem" -in "$work/cert.pem" -passout pass:awc

password=$(openssl rand -hex 16)
printf '%s' "$password" > "$root/keychain.password"
chmod 600 "$root/keychain.password"
rm -f "$root/awc-sign.keychain-db"
security create-keychain -p "$password" "$root/awc-sign.keychain-db"
security import "$root/awc-local-codesign.p12" -k "$root/awc-sign.keychain-db" -P awc -A
security unlock-keychain -p "$password" "$root/awc-sign.keychain-db"
echo "awc-sign-identity: identity ready in $root"
