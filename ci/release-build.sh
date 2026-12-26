#!/bin/sh
# Builds the release binary the way deploy/Dockerfile does (inside the toolchain container): ci/release-build.sh <directory>
# writes <directory>/schulkern. Keep the two alike. The image build packs the API documents and the migrations
# in its own copy of the sources; here the sources are the working copy, so go build gets these files through an overlay
# (<directory>/release-overlay.json) and nothing in the working copy changes.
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
# The migrations too: one packed file with a list in the place of the files.
sh migrations/pack.sh "$out"
for path in "$(pwd)"/migrations/*.sql; do replace="$replace,\"$path\":\"\""; done
for name in all.sql.gz list.sql.txt; do replace="$replace,\"$(pwd)/migrations/$name\":\"$out/$name\""; done
printf '{"Replace":{%s}}\n' "$replace" > "$out/release-overlay.json"
stamp=$(sh internal/seed/stamp.sh)
CGO_ENABLED=0 go build -trimpath -tags grpcnotrace -overlay "$out/release-overlay.json" -ldflags="-s -w -X github.com/helios57/schulkern/backend/internal/app.seedStamp=$stamp" -o "$out/schulkern" ./cmd/schulkern
