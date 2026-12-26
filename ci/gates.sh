#!/bin/sh
# The single entry point for every gate, the same on a developer machine and in CI (AGENTS.md §10).
# Host requirements: Docker (with Compose) and a POSIX shell. Go, Node, the browsers, PostgreSQL 18
# and Mailpit all run in pinned containers (deploy/compose.yaml, ci/toolchain/Dockerfile).
#
#   ci/gates.sh                              all gates
#   ci/gates.sh --only "gofmt go-test"       some gates while working on a slice (or GATES_ONLY=…)
#   ci/gates.sh --except "go-test journeys"  all gates but these (or GATES_EXCEPT=…)
#   ci/gates.sh --only journeys --shard 2/6  the second of six parts of the journey suite, kept as a
#                                            blob report for the gate journeys-report
#                                            (or SCHULKERN_E2E_SHARD=2/6; ci/gates-inner.sh)
#   SCHULKERN_GO_SHARD=1/3 ci/gates.sh --only go-test   the first of three parts of the Go tests
#
# The CI workflow (.github/workflows/gates.yml) runs these same gates in parallel jobs with
# --only, --except and --shard; its last job merges the journey shards and judges them with
# --only journeys-report. Locally one call without options runs everything.
#
# The gates run in the toolchain container (ci/gates-inner.sh), except "image": it builds the release
# image (deploy/Dockerfile) with the host's Docker and judges it (ci/check-image.sh).
# It works in a git worktree too (ci/compose.sh), and next to another run on the same machine: the
# database sweep leaves the other run's databases alone, and the services stop with the last run.
set -eu
cd "$(dirname "$0")/.."

while [ $# -gt 0 ]; do
  case "$1" in
    --only) [ $# -ge 2 ] || { echo "gates: --only needs the gate names"; exit 2; }; GATES_ONLY=$2; shift 2 ;;
    --except) [ $# -ge 2 ] || { echo "gates: --except needs the gate names"; exit 2; }; GATES_EXCEPT=$2; shift 2 ;;
    --shard) [ $# -ge 2 ] || { echo "gates: --shard needs i/N"; exit 2; }; SCHULKERN_E2E_SHARD=$2; shift 2 ;;
    *) echo "gates: unknown option \"$1\"; nothing was judged (usage: ci/gates.sh [--only \"<gates>\" | --except \"<gates>\"] [--shard i/N])"; exit 2 ;;
  esac
done

. ci/compose.sh
build_toolchain

if [ -n "$git_common" ]; then
  set -- -v "$git_common:/gitcommon" -e "GIT_DIR=/gitcommon/worktrees/$git_worktree" -e GIT_WORK_TREE=/work
else
  set --
fi
# GATES_ONLY or GATES_EXCEPT may name "image"; the container's gates get the rest.
image_gate=1
inner=1
if [ -n "${GATES_ONLY:-}" ]; then
  image_gate=""
  rest=""
  for name in $GATES_ONLY; do
    if [ "$name" = image ]; then image_gate=1; else rest="$rest $name"; fi
  done
  GATES_ONLY=${rest# }
  [ -n "$GATES_ONLY" ] || inner=""
fi
if [ -n "${GATES_EXCEPT:-}" ]; then
  rest=""
  for name in $GATES_EXCEPT; do
    if [ "$name" = image ]; then image_gate=""; else rest="$rest $name"; fi
  done
  GATES_EXCEPT=${rest# }
fi
export GATES_ONLY="${GATES_ONLY:-}" GATES_EXCEPT="${GATES_EXCEPT:-}"
export SCHULKERN_E2E_SHARD="${SCHULKERN_E2E_SHARD:-}" SCHULKERN_E2E_SHARDS="${SCHULKERN_E2E_SHARDS:-}"
export SCHULKERN_GO_SHARD="${SCHULKERN_GO_SHARD:-}" SCHULKERN_GO_SHARDS="${SCHULKERN_GO_SHARDS:-}"

# The privacy gate's denylist lives outside the repository (AGENTS.md §9): CI sets
# SCHULKERN_PRIVACY_DENYLIST from its secret, a developer machine keeps it in this file. The
# container sees neither the host's home nor its environment, so the list goes in as a variable.
if [ -z "${SCHULKERN_PRIVACY_DENYLIST:-}" ] && [ -f "${HOME:-}/.config/schulkern/making-of-denylist.txt" ]; then
  SCHULKERN_PRIVACY_DENYLIST=$(cat "$HOME/.config/schulkern/making-of-denylist.txt")
fi
export SCHULKERN_PRIVACY_DENYLIST="${SCHULKERN_PRIVACY_DENYLIST:-}"

status=0
if [ -n "$inner" ]; then
  start_run
  # Merging the reports of the parts opens no database and sends no mail: PostgreSQL and Mailpit stay down.
  no_deps=""
  if [ "$GATES_ONLY" = "install journeys-report" ]; then no_deps="--no-deps"; fi
  $compose run $no_deps --rm -T -e SCHULKERN_PRIVACY_DENYLIST -e CI -e SCHULKERN_STEPS_BASE \
    -e GATES_EXCEPT -e SCHULKERN_E2E_SHARD -e SCHULKERN_E2E_SHARDS -e SCHULKERN_GO_SHARD -e SCHULKERN_GO_SHARDS "$@" dev sh ci/gates-inner.sh || status=$?
  stop_services
fi

# The release image: it builds, holds the release binary only (no schulkern-e2e, no pprof), runs
# as a numeric non-root user, stays under the budget and starts in its FROM scratch file system.
if [ -n "$image_gate" ]; then
  printf '\n=== image ===\n'
  if sh ci/image.sh "schulkern:gate-$project"; then
    docker image rm "schulkern:gate-$project" > /dev/null 2>&1 || true
    echo "ok    image"
    [ "$status" -ne 0 ] || echo "image gate ok: the gates above and the image are green"
  else
    docker image rm "schulkern:gate-$project" > /dev/null 2>&1 || true
    echo "FAIL  image"
    echo "GATES FAILED: image"
    status=1
  fi
fi
exit $status
