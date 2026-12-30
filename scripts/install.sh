#!/bin/zsh
# Builds Deskbuoy, puts it in the Applications folder inside your home folder and opens it.
# If Deskbuoy is already in the main Applications folder, it is updated there.
# Run it again to update.
set -eu
here=${0:A:h}
app=$HOME/Applications/Deskbuoy.app
[[ -d /Applications/Deskbuoy.app && ! -d $app ]] && app=/Applications/Deskbuoy.app   # update the copy that is there
new=$(mktemp -d)
trap 'rm -rf "$new"' EXIT
"$here/package.sh" "$new"
launchctl bootout gui/$(id -u)/deskbuoy.host 2>/dev/null || true
mkdir -p "${app:h}"
[[ -d $app ]] && rm -rf "$app"
mv "$new/Deskbuoy.app" "$app"
open "$app"
echo "Deskbuoy is open. Continue in its window."
