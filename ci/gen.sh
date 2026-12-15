#!/bin/sh
# Regenerates the Go and TypeScript code from proto/ and the API documentation (inside the toolchain container:
# ci/dev.sh npm run gen). The documentation (backend/internal/apidocs) comes from the buf image with its comments and
# from authz (backend/tools/apidocs, slice 1D.21); it fails when an RPC has no authz rule, no comment, or a comment that
# names no error code and is not on ci/apidocs-no-errors.txt.
set -eu
cd "$(dirname "$0")/../proto"
if ! find . -name '*.proto' | grep -q .; then
  echo "gen: no .proto files yet (the first package arrives in slice K3)"
  exit 0
fi
../node_modules/.bin/buf generate
image=$(mktemp)
trap 'rm -f "$image"' EXIT
../node_modules/.bin/buf build -o "$image"
cd ../backend
go run ./tools/apidocs -image "$image" -out internal/apidocs -no-errors ../ci/apidocs-no-errors.txt \
  -guide ../docs/api/README.md -glossary ../docs/GLOSSARY.md -profiles ../docs/user-profiles/PROFILES.md
