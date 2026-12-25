#!/bin/sh
# Writes web/vendor/LICENSES-GO.txt.gz: the licenses of everything from others that is in the program. Run it where Go is, from the top folder, when go.mod changes.
set -e
OUT=/tmp/licenses.txt
{ echo "Attic is written in Go and contains these packages of others, with thanks. Their licenses:"; echo
echo "==== Go"; echo; cat "$(go env GOROOT)/LICENSE"; echo
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' . | sort -u | while read -r name version dir; do
  echo "==== $name $version"; echo
  found=; for f in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do [ -f "$f" ] && { cat "$f"; echo; found=1; }; done
  [ -n "$found" ] || { echo "no license for $name" >&2; exit 1; }
done; } > "$OUT"
gzip -9nc "$OUT" > web/vendor/LICENSES-GO.txt.gz
