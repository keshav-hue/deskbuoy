#!/bin/zsh
# Collects the licenses of everything compiled into the link helper and the Windows app.
# Run after changing link/go.mod or windows/go.mod.
set -eu
root=${0:A:h:h}
{
  echo "Deskbuoy includes the following software. Each part keeps its own license."
  for file in LICENSE PATENTS; do
    [[ -f $(go env GOROOT)/$file ]] && { printf '\n\n======== Go (%s)\n\n' $file; cat "$(go env GOROOT)/$file"; }
  done
  format='{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}'
  { (cd "$root/link" && go list -deps -f $format . && GOOS=windows GOARCH=amd64 go list -deps -f $format .)
    (cd "$root/windows" && GOOS=windows GOARCH=amd64 go list -deps -f $format .) } | sort -u | grep . |
  while read -r name version folder; do
    for file in "$folder"/(LICENSE|LICENCE|COPYING|NOTICE|PATENTS)*(N.) "$folder"/LICENSES/*.txt(N.) "$folder"/webviewloader/sdk/LICENSE*(N.); do
      printf '\n\n======== %s %s (%s)\n\n' "$name" "$version" "${file#$folder/}"; cat "$file"
    done
  done
} > "$root/THIRD_PARTY_LICENSES"
