#!/bin/sh
# Runs one command in the toolchain container: ci/dev.sh go test ./...   (working directory: /work)
# Set DEV_WORKDIR to run elsewhere: DEV_WORKDIR=/work/backend ci/dev.sh go vet ./...
# The services it starts stay up; the next ci/gates.sh or ci/profile.sh removes them (ci/clean.sh too).
set -eu
cd "$(dirname "$0")/.."
. ci/compose.sh
if [ -n "$git_common" ]; then
  set -- -v "$git_common:/gitcommon" -e "GIT_DIR=/gitcommon/worktrees/$git_worktree" -e GIT_WORK_TREE=/work dev "$@"
else
  set -- dev "$@"
fi
exec $compose run --rm -T -w "${DEV_WORKDIR:-/work}" "$@"
