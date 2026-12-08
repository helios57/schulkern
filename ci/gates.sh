#!/bin/sh
# The single entry point for every gate, the same on a developer machine and in CI (AGENTS.md §10).
# Host requirements: Docker (with Compose) and a POSIX shell. Go, Node, the browsers, PostgreSQL 18
# and Mailpit all run in pinned containers (deploy/compose.yaml, ci/toolchain/Dockerfile).
#
#   ci/gates.sh                      all gates
#   GATES_ONLY="gofmt go-test" ci/gates.sh   some gates while working on a slice
#
# It works in a git worktree too (ci/compose.sh), and next to another run on the same machine: the
# database sweep leaves the other run's databases alone, and the services stop with the last run.
set -eu
cd "$(dirname "$0")/.."
. ci/compose.sh
build_toolchain

if [ -n "$git_common" ]; then
  set -- -v "$git_common:/gitcommon" -e "GIT_DIR=/gitcommon/worktrees/$git_worktree" -e GIT_WORK_TREE=/work
else
  set --
fi
status=0
start_run
$compose run --rm -T "$@" dev sh ci/gates-inner.sh || status=$?
stop_services
exit $status
