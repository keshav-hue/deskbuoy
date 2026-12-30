#!/bin/bash
# Builds the Windows version on a Mac, on Linux or in Git Bash:  dist/Deskbuoy-Windows/
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(cat VERSION)
cp host/Sources/Deskbuoy/web/{index.html,login.html,icon.png} windows/web/
out=$PWD/dist/Deskbuoy-Windows
mkdir -p "$out"
export CGO_ENABLED=0
# The tool runs on this computer; only what follows is for Windows.
(cd windows && go run github.com/tc-hib/go-winres@v0.3.3 make --in winres.json --arch amd64 --product-version "$version.0" --file-version "$version.0")
export GOOS=windows GOARCH=amd64
(cd windows && go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$version" -o "$out/Deskbuoy.exe" .) &
app=$!
(cd link && go build -trimpath -ldflags "-s -w" -o "$out/DeskbuoyLink.exe" .)
wait $app
cp LICENSE THIRD_PARTY_LICENSES "$out/"
echo "Built $out"
