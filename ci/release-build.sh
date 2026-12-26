#!/bin/sh
# Builds the release binary the way deploy/Dockerfile does (inside the toolchain container): ci/release-build.sh <directory>
# writes <directory>/schulkern. Keep the two alike. The image build packs the API documents in its own copy of the sources; here
# the sources are the working copy, so go build gets the packed files through an overlay (<directory>/release-overlay.json)
# and nothing in the working copy changes.
set -eu
out=$(cd "$1" && pwd)
cd "$(dirname "$0")/../backend"
docs=$(pwd)/internal/apidocs
replace=""
for path in "$docs"/*.json "$docs"/*.txt "$docs"/*.md; do
  name=$(basename "$path")
  gzip -9nc "$docs/$name" > "$out/$name.gz"
  replace="$replace${replace:+,}\"$docs/$name\":\"\",\"$docs/$name.gz\":\"$out/$name.gz\""
done
printf '{"Replace":{%s}}\n' "$replace" > "$out/release-overlay.json"
CGO_ENABLED=0 go build -trimpath -tags grpcnotrace -overlay "$out/release-overlay.json" -ldflags='-s -w' -o "$out/schulkern" ./cmd/schulkern
