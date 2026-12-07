#!/bin/sh
# Regenerates the Go and TypeScript code from proto/ (inside the toolchain container: ci/dev.sh npm run gen).
set -eu
cd "$(dirname "$0")/../proto"
if ! find . -name '*.proto' | grep -q .; then
  echo "gen: no .proto files yet (the first package arrives in slice K3)"
  exit 0
fi
../node_modules/.bin/buf generate
