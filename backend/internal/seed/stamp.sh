#!/bin/sh
# Prints the stamp of the demo's example data: a checksum of the sources of this package, without its tests, and of the
# example logins, which their feature holds. A change elsewhere of how a feature stores them comes with the nightly load. The image (deploy/Dockerfile) and
# ci/release-build.sh link it into the binary (app.seedStamp), and `demo-reset --if-unseeded`, which runs with every rollout, loads the
# data again when the stamp in the database is another one (REQ-TECH-QA-012).
set -eu
cd "$(dirname "$0")"
sum=$(for f in *.go ../domain/logins/example.go; do case $f in *_test.go) ;; *) printf '%s\n' "$f"; cat "$f" ;; esac; done | sha256sum | cut -c1-24)
[ "${#sum}" -eq 24 ] || { echo "stamp.sh: no checksum" >&2; exit 1; }
printf 'seed-%s\n' "$sum"
