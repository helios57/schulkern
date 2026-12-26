#!/bin/sh
# Judges how a release binary was built, the same for the binary of the gate "release-binary" (ci/release-build.sh) and for the one
# in the image (deploy/Dockerfile, ci/check-image.sh): ci/check-release-build.sh <binary>
#   - go build wrote the flags of the release into it;
#   - the stamp of the demo's example data is in it (backend/internal/seed/stamp.sh);
#   - the API documents are in it packed (backend/internal/apidocs): a line of each, as the source holds it, is not there as text;
#   - so are the migrations (backend/migrations/pack.sh).
# A POSIX shell is enough (the image gate runs on the host). Exit 1 on a finding, 2 when nothing was measured.
set -eu
binary=$1
docs="$(dirname "$0")/../backend/internal/apidocs"
bad=0
[ -s "$binary" ] || { echo "release build: not measured: no binary at $binary"; exit 2; }
for flag in -tags=grpcnotrace -trimpath=true CGO_ENABLED=0; do
  if ! grep -a -q "^build$(printf '\t')$flag\$" "$binary"; then
    echo "release build: the binary was built without $flag"
    bad=1
  fi
done
stamp=$(sh "$(dirname "$0")/../backend/internal/seed/stamp.sh")
if ! grep -a -q -F -- "$stamp" "$binary"; then
  echo "release build: the binary does not hold the stamp of the example data ($stamp): a rollout would not load changed ones"
  bad=1
fi
packed() { # packed <document> <a text that stands in it>
  grep -q -F -- "$2" "$docs/$1" || { echo "release build: not measured: $1 does not hold the text this check looks for: $2"; exit 2; }
  if grep -a -q -F -- "$2" "$binary"; then
    echo "release build: the binary holds $1 as text; the build packs it (gzip) before go build"
    bad=1
  fi
}
packed openapi.json '"$ref": "#/components/schemas/Error"'
packed methods.json '"service": "AccountService"'
# llms.txt and the guides: the longest line of each stands nowhere else.
for path in "$docs"/*.txt "$docs"/*.md; do
  packed "$(basename "$path")" "$(LC_ALL=C awk 'length($0) > length(l) { l = $0 } END { print l }' "$path")"
done
text='CREATE TABLE schema_migrations'
grep -q -F "$text" "$docs/../../migrations/0001_infra_base.sql" || { echo "release build: not measured: the first migration does not hold the text this check looks for: $text"; exit 2; }
if grep -a -q -F "$text" "$binary"; then
  echo "release build: the binary holds the migrations as text; the build packs them (backend/migrations/pack.sh) before go build"
  bad=1
fi
[ "$bad" -eq 0 ] || exit 1
echo "release build: ok (the flags of the release, the API documents and the migrations packed)"
