#!/bin/sh
# Installs the npm workspaces when they are not current (inside the toolchain container; used by the
# gates and by ci/profile.sh). node_modules lives in named volumes; the mark is the hash of the
# lockfile and of the three package.json files, so a changed dependency list never runs against
# stale modules, also when the lockfile was not regenerated (npm ci then fails and says so).
#
# The volumes belong to the compose project, and every working copy is a project of its own
# (ci/compose.sh), so a worktree with another lockfile has its own modules. Two runs in one working
# copy (the gates next to ci/dev.sh) share them: the install is serialised with a lock, the second
# run waits and then finds the modules current. The lock file sits in the cache volume that all
# projects share and carries the project's name, so only runs of one project wait for each other.
set -eu
cd "$(dirname "$0")/.."
want=$(cat package-lock.json package.json frontend/package.json e2e/package.json | sha256sum | cut -d' ' -f1)
lock=/cache/npm-install-${SCHULKERN_COMPOSE_PROJECT:-schulkern}.lock
[ -d /cache ] || lock=/tmp/npm-install.lock
exec 9> "$lock"
flock 9
if [ "$(cat node_modules/.lock-sha 2>/dev/null)" != "$want" ]; then
  rm -f node_modules/.lock-sha
  npm ci
  echo "$want" > node_modules/.lock-sha
else
  echo "node_modules is current"
fi
