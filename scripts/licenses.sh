#!/bin/zsh
# Collects the licenses of everything compiled into the link helper. Run after changing link/go.mod.
set -eu
root=${0:A:h:h}
cd "$root/link"
{
  echo "Deskbuoy includes the following software. Each part keeps its own license."
  for file in LICENSE PATENTS; do
    [[ -f $(go env GOROOT)/$file ]] && { printf '\n\n======== Go (%s)\n\n' $file; cat "$(go env GOROOT)/$file"; }
  done
  go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' . | sort -u | grep . |
  while read -r name version folder; do
    for file in "$folder"/(LICENSE|LICENCE|COPYING|NOTICE|PATENTS)*(N.); do
      printf '\n\n======== %s %s (%s)\n\n' "$name" "$version" "${file:t}"; cat "$file"
    done
  done
} > "$root/THIRD_PARTY_LICENSES"
