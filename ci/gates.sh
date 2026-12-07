#!/bin/sh
# The single entry point for every gate, the same on a developer machine and in CI (AGENTS.md §10).
# Host requirements: Docker (with Compose) and a POSIX shell. Go, Node, the browsers, PostgreSQL 18
# and Mailpit all run in pinned containers (deploy/compose.yaml, ci/toolchain/Dockerfile).
#
#   ci/gates.sh                      all gates
#   GATES_ONLY="gofmt go-test" ci/gates.sh   some gates while working on a slice
set -eu
cd "$(dirname "$0")/.."
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'
compose="docker compose --progress=quiet -f deploy/compose.yaml"

if ! docker compose --progress=plain -f deploy/compose.yaml build dev > ci/.build.log 2>&1; then
  cat ci/.build.log
  rm -f ci/.build.log
  exit 1
fi
rm -f ci/.build.log
status=0
$compose run --rm -T dev sh ci/gates-inner.sh || status=$?
# The services hold only disposable test data; stop them, keep the volumes (caches) for the next run.
$compose stop >/dev/null 2>&1 || true
exit $status
