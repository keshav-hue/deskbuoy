#!/bin/zsh
# Prints the keychain and certificate used to sign Deskbuoy, creating them the first time.
#
# macOS remembers permissions per signer. With the same certificate every time, an update keeps its
# permissions. The certificate is made on this Mac, is used for nothing else, and is not an Apple certificate.
# Releases use the project's own one, passed in DESKBUOY_SIGN_P12 (base64) and DESKBUOY_SIGN_PASSWORD.
set -eu
umask 077
home=${DESKBUOY_SIGN_HOME:-$HOME/Library/Application Support/Deskbuoy Signing}
keychain=$home/signing.keychain-db
secret=$home/password
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

if [[ ! -f $keychain || ! -f $secret ]]; then
  mkdir -p "$home"
  if [[ -n ${DESKBUOY_SIGN_P12:-} ]]; then
    printf %s "$DESKBUOY_SIGN_P12" | base64 -D > "$work/id.p12"
    pass=$DESKBUOY_SIGN_PASSWORD
  else
    pass=$(/usr/bin/openssl rand -hex 24)
    printf '%s\n' '[req]' 'distinguished_name=name' 'x509_extensions=ext' 'prompt=no' '[name]' 'CN=Deskbuoy Local Signing' \
      '[ext]' 'basicConstraints=critical,CA:false' 'keyUsage=critical,digitalSignature' 'extendedKeyUsage=critical,codeSigning' > "$work/conf"
    /usr/bin/openssl req -x509 -newkey rsa:3072 -nodes -sha256 -days 7300 -config "$work/conf" -keyout "$work/key" -out "$work/cert" 2>/dev/null
    /usr/bin/openssl pkcs12 -export -inkey "$work/key" -in "$work/cert" -out "$work/id.p12" -passout "pass:$pass"
  fi
  lock=$(/usr/bin/openssl rand -hex 24)
  rm -f "$keychain"
  security create-keychain -p "$lock" "$keychain"
  security import "$work/id.p12" -k "$keychain" -P "$pass" -T /usr/bin/codesign >/dev/null
  security unlock-keychain -p "$lock" "$keychain"
  security set-key-partition-list -S apple-tool:,apple: -s -k "$lock" "$keychain" >/dev/null 2>&1
  print -r -- "$lock" > "$secret"
fi
security unlock-keychain -p "$(<"$secret")" "$keychain"
security set-keychain-settings "$keychain"   # no automatic locking during a build
print -r -- "$keychain"
security find-certificate -c Deskbuoy -Z "$keychain" | awk '/SHA-1/{print $3; exit}'
