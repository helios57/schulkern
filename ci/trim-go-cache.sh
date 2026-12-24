#!/bin/sh
# Removes what nobody used for 48 hours from the Go build cache ($GOCACHE), at most once a day. Go does so only after five days, and the
# working copies of one machine share the cache: two of them building with -race filled a disk within a day.
#
#   ci/trim-go-cache.sh        runs inside the toolchain container; ci/gates-inner.sh calls it before the gates
#
# Safe while another run builds: Go sets the time of an entry anew when it uses one older than an hour, and an entry that is gone is built
# again. Only Go's own entries go (<two hex digits>/<hash>-a, and <hash>-d, which is a directory for an executable), as `go clean -cache`
# and Go's own trimming take them. The marker is set first, so that a second run at the same moment has nothing to do.
set -eu
cache=${GOCACHE:-$(go env GOCACHE)}
[ -d "$cache" ] || exit 0
marker="$cache/schulkern-trimmed"
[ -z "$(find "$marker" -mmin -1440 2> /dev/null)" ] || exit 0
: > "$marker"
gone=0
for dir in "$cache"/[0-9a-f][0-9a-f]; do
  [ -d "$dir" ] || continue
  # What another run removes at the same time is gone either way.
  n=$(find "$dir" -mindepth 1 -maxdepth 1 \( -name '*-a' -o -name '*-d' \) -mmin +2880 -print -exec rm -rf {} + 2> /dev/null | wc -l) || n=0
  gone=$((gone + n))
done
echo "go cache: $gone entries nobody used for 48 hours removed"
