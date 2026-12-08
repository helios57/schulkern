#!/bin/sh
# The manifest rehearsal (ADR-25, REQ-TECH-OPS-001, UJ-12.S1 and S4), locally the same as in CI
# (.github/workflows/rehearsal.yml). Host requirements: Docker and a POSIX shell.
#
#   1. builds and judges the release image (ci/image.sh) as schulkern:rehearsal;
#   2. starts a runner container (ci/rehearsal/Dockerfile: Docker CLI, kind, kubectl) with the
#      host's Docker socket, which creates a throwaway kind cluster and runs ci/rehearsal-inner.sh:
#      bootstrap, the refusal without field keys, init, the network policy, the K2 and K4 smoke
#      against the real image, a backup, the restore test and a full restore;
#   3. removes the cluster and the image again (the toolchain and runner images and caches stay).
set -eu
cd "$(dirname "$0")/.."
. ci/compose.sh
build_toolchain
image=schulkern:rehearsal
cleanup() {
  docker run --rm -v /var/run/docker.sock:/var/run/docker.sock schulkern-rehearsal:local \
    kind delete cluster --name schulkern-rehearsal > /dev/null 2>&1 || true
  docker image rm "$image" > /dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM

sh ci/image.sh "$image"
docker build -q -t schulkern-rehearsal:local ci/rehearsal > /dev/null
# The checkout as the Docker daemon sees it (the Windows form in Git Bash), for the smoke test's
# toolchain container that the runner starts.
repo_host=$(pwd -W 2> /dev/null || pwd -P)
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock -v "$repo_host:/work" -w /work \
  -e REPO_HOST="$repo_host" -e IMAGE="$image" \
  schulkern-rehearsal:local sh ci/rehearsal-inner.sh
