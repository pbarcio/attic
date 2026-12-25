#!/bin/sh
# Tries internal/remote out against a real server with shared folders, in two throwaway containers. Needs Docker.
set -e
cd "$(dirname "$0")/.."
end() { docker rm -f attic-smb >/dev/null 2>&1 || true; rm -rf "$T"; }
T=$(mktemp -d); trap end EXIT; docker rm -f attic-smb >/dev/null 2>&1 || true
docker build -q -t attic-smb:test tools/samba >/dev/null
docker run -d --name attic-smb --network none attic-smb:test >/dev/null; sleep 2
docker cp -q attic-smb:/srv/media/big.bin "$T/big.bin"; chmod 644 "$T/big.bin"; chmod 755 "$T"
docker run --rm --network container:attic-smb -v "$PWD:/src:ro" -v "$T:/t:ro" -v "${GOMODCACHE:-$HOME/go/pkg/mod}:/go/pkg/mod" -v "${GOCACHE:-$HOME/.cache/go-build}:/root/.cache/go-build" -w /src \
  -e ATTIC_TEST_SMB=127.0.0.1 -e ATTIC_TEST_SMB_BIG=/t/big.bin golang:alpine go test -count=1 -v -run TestSharedFolders ./internal/remote
[ -z "$LOG" ] || docker logs attic-smb
