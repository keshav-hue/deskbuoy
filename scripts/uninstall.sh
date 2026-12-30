#!/bin/zsh
# Stops Deskbuoy and removes the app. Your login and Tailscale sign-in are kept, see below.
set -u
for app in "$HOME/Applications/Deskbuoy.app" /Applications/Deskbuoy.app; do
  [[ -d $app ]] || continue
  "$app/Contents/MacOS/Deskbuoy" stop >/dev/null 2>&1
  rm -rf "$app"
  echo "Removed $app"
done
echo "To forget the login and the Tailscale device key too, delete this folder:"
echo "  $HOME/Library/Application Support/Deskbuoy"
echo "And, if you built it yourself, its signing certificate:"
echo "  $HOME/Library/Application Support/Deskbuoy Signing"
echo "Then remove the device at https://login.tailscale.com/admin/machines"
