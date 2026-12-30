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
for file in LICENSE THIRD_PARTY_LICENSES; do [[ -f $root/$file ]] && cp "$root/$file" "$app/Contents/Resources/"; done

info=$app/Contents/Info.plist
plutil -create xml1 "$info"
for pair in CFBundleIdentifier=$id CFBundleName=Deskbuoy CFBundleExecutable=Deskbuoy CFBundlePackageType=APPL \
  CFBundleShortVersionString=$(<"$root/VERSION") CFBundleVersion=$(<"$root/VERSION") LSMinimumSystemVersion=14.0; do
  plutil -insert "${pair%%=*}" -string "${pair#*=}" "$info"
done
plutil -insert LSUIElement -bool true "$info"
codesign --force --sign - --identifier "$id.link" "$app/Contents/MacOS/DeskbuoyLink" 2>/dev/null
codesign --force --sign - "$app" 2>/dev/null
codesign --verify --strict --deep "$app"
echo "Built $app"
