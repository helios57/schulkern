#!/bin/sh
# The single entry point for every gate, the same on a developer machine and in CI (AGENTS.md §10).
# Host requirements: Docker (with Compose) and a POSIX shell. Go, Node, the browsers, PostgreSQL 18
# and Mailpit all run in pinned containers (deploy/compose.yaml, ci/toolchain/Dockerfile).
#
#   ci/gates.sh                      all gates
#   GATES_ONLY="gofmt go-test" ci/gates.sh   some gates while working on a slice
#
# The gates run in the toolchain container (ci/gates-inner.sh), except "image": it builds the release
# image (deploy/Dockerfile) with the host's Docker and judges it (ci/check-image.sh).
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
# GATES_ONLY may name "image"; the container's gates get the rest.
image_gate=1
inner=1
if [ -n "${GATES_ONLY:-}" ]; then
  image_gate=""
  rest=""
  for name in $GATES_ONLY; do
    if [ "$name" = image ]; then image_gate=1; else rest="$rest $name"; fi
  done
  GATES_ONLY=${rest# }
  export GATES_ONLY
  [ -n "$GATES_ONLY" ] || inner=""
fi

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
  $compose run --rm -T -e SCHULKERN_PRIVACY_DENYLIST -e CI -e SCHULKERN_STEPS_BASE "$@" dev sh ci/gates-inner.sh || status=$?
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
