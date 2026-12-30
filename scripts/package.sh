#!/bin/zsh
# Builds Deskbuoy.app into the given folder (default: dist).
set -eu
root=${0:A:h:h}
out=${1:-$root/dist}
id=${DESKBUOY_ID:-deskbuoy.host}   # the checks use another one
command -v swift >/dev/null || { echo "Install Apple's command line tools first:  xcode-select --install"; exit 1; }
command -v go >/dev/null || { echo "Install Go first:  https://go.dev/dl  or  brew install go"; exit 1; }

echo "Building. The first time takes a few minutes…"
swift build -c release --package-path "$root/host" >"$root/host/.build.log" 2>&1 & app_build=$!
(cd "$root/link" && go build -trimpath -ldflags="-s -w" -o "$root/host/.build/DeskbuoyLink" .) & link_build=$!
wait $app_build || { grep error "$root/host/.build.log" || cat "$root/host/.build.log"; exit 1; }
wait $link_build

app=$out/Deskbuoy.app
mkdir -p "$out"
[[ -d $app ]] && rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources/web"
cp "$root/host/.build/release/Deskbuoy" "$root/host/.build/DeskbuoyLink" "$app/Contents/MacOS/"
strip -Sx "$app/Contents/MacOS/Deskbuoy"   # drops debug details such as folder names of this Mac
cp "$root/host/Sources/Deskbuoy/web/"*.html "$app/Contents/Resources/web/"
cp "$root/assets/Deskbuoy.icns" "$app/Contents/Resources/"
for file in LICENSE THIRD_PARTY_LICENSES; do [[ -f $root/$file ]] && cp "$root/$file" "$app/Contents/Resources/"; done

info=$app/Contents/Info.plist
plutil -create xml1 "$info"
for pair in CFBundleIdentifier=$id CFBundleName=Deskbuoy CFBundleExecutable=Deskbuoy CFBundlePackageType=APPL CFBundleIconFile=Deskbuoy \
  CFBundleShortVersionString=$(<"$root/VERSION") CFBundleVersion=$(<"$root/VERSION") LSMinimumSystemVersion=14.0; do
  plutil -insert "${pair%%=*}" -string "${pair#*=}" "$info"
done
plutil -insert NSLocalNetworkUsageDescription -string "Deskbuoy sends the screen straight to your device when both are on the same network." "$info"
plutil -insert LSUIElement -bool true "$info"
signer=("${(@f)$("$root/scripts/signing.sh")}")
# macOS 26 and older only find the certificate if its keychain is on the search list. Add it just for signing.
lists=("${(@f)$(security list-keychains -d user | sed -E 's/^ *"//; s/"$//')}")
lists=("${(@)lists:#$signer[1]}")
restore() { security list-keychains -d user -s "$lists[@]"; }
trap restore EXIT
trap 'exit 1' INT TERM HUP
security list-keychains -d user -s "$lists[@]" "$signer[1]"
sign() {
  local message
  message=$(codesign --force --timestamp=none --keychain "$signer[1]" --sign "$signer[2]" "$@" 2>&1) && return
  echo "Signing failed: $message"
  exit 1
}
sign --identifier "$id.link" "$app/Contents/MacOS/DeskbuoyLink"
sign "$app"
codesign --verify --strict --deep "$app"
echo "Built $app"
