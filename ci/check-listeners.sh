#!/bin/sh
# One listening socket (ADR-11): the release wiring opens it in exactly one place,
# internal/app/app.go. A second listener in internal/ or in cmd/schulkern (a debug port, a control
# port) would be a second way in. The run of the binary (backend/tools/releasecheck) counts the
# sockets that really listen; this check names the line.
#
#   sh ci/check-listeners.sh [backend directory]
set -eu
cd "${1:-$(dirname "$0")/../backend}"
found=$(grep -rnE --include='*.go' --exclude='*_test.go' \
  '\bListen[A-Za-z]*\(|ListenConfig|FileListener|FilePacketConn' internal cmd/schulkern) || [ $? -eq 1 ]
if [ "$(printf '%s\n' "$found" | grep -c .)" -ne 1 ] || ! printf '%s\n' "$found" | grep -q '^internal/app/app\.go:'; then
  echo "listeners: internal/ and cmd/schulkern must open a listening socket in exactly one place, internal/app/app.go; found:"
  printf '%s\n' "${found:-(none)}"
  exit 1
fi
echo "listeners: ok (one place opens a listening socket: ${found%%:*}, line $(printf '%s' "$found" | cut -d: -f2))"
