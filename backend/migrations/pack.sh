#!/bin/sh
# Packs the migrations for a release build (deploy/Dockerfile, ci/release-build.sh; backend/internal/migrate, Packed and List):
# sh backend/migrations/pack.sh <directory>
set -eu
out=$(cd "$1" && pwd)
cd "$(dirname "$0")"
cat [0-9]*.sql | gzip -9nc > "$out/all.sql.gz"
for file in [0-9]*.sql; do
  sum=$(sha256sum < "$file")
  echo "${sum%% *} $(wc -c < "$file") $file"
done > "$out/list.sql.txt"
