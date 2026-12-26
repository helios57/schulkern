#!/bin/sh
# Builds the release image (deploy/Dockerfile) and judges it: the gate "image" of ci/gates.sh, and
# the first step of ci/rehearsal.sh. Runs on the host (Docker and a POSIX shell).
#
#   sh ci/image.sh [tag]      default tag: schulkern:local-<short sha>
#   BUILD_ID=0.1.42-abc1234 sh ci/image.sh <tag>   the build ID CI stamps (default: the short sha)
# Prints the tag and the image ID last. The image stays for the caller; ci/gates.sh removes it.
set -eu
cd "$(dirname "$0")/.."
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'
sha=$(git rev-parse --short=7 HEAD)
build_id=$sha
# A tree with changes is not the commit: its build says so (as Go's own VCS stamp would).
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then build_id="$sha+dirty"; fi
build_id=${BUILD_ID:-$build_id}
tag=${1:-schulkern:local-$sha}
# A host directory of its own: ci/.out may belong to the toolchain container's user (CI runner).
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

if ! docker build --progress=plain -f deploy/Dockerfile --build-arg "BUILD_ID=$build_id" -t "$tag" . > "$out/image-build.log" 2>&1; then
  tail -n 60 "$out/image-build.log"
  echo "image: the build failed"
  exit 1
fi
user=$(docker image inspect "$tag" --format '{{.Config.User}}')
container=$(docker create "$tag")
rc=0
docker export "$container" > "$out/image-rootfs.tar" || rc=$?
docker rm "$container" > /dev/null
[ "$rc" -eq 0 ] || { echo "image: not measured: docker export failed"; exit 2; }
budget=$(sed -n 's/.*"binaryBytes": *\([0-9][0-9]*\).*/\1/p' ci/budgets.json)
[ -n "$budget" ] || { echo "image: not measured: ci/budgets.json has no binaryBytes"; exit 2; }
rc=0
sh ci/check-image.sh "$out/image-rootfs.tar" "$user" "$budget" || rc=$?
rm -f "$out/image-rootfs.tar"
[ "$rc" -eq 0 ] || exit "$rc"

# It starts in its own file system (static, time zones linked in) and refuses a missing
# configuration by name; no shell is needed for that.
rc=0
docker run --rm --network none "$tag" > "$out/image-run.log" 2>&1 || rc=$?
if [ "$rc" -ne 1 ] || ! grep -q 'SCHULKERN_ENV is required' "$out/image-run.log"; then
  cat "$out/image-run.log"
  echo "image: without configuration the binary must refuse to start, by name (exit 1); it exited $rc"
  exit 1
fi
# The init container of the backup pods: copy-self into a writable volume.
rc=0
docker run --rm --network none --read-only --tmpfs /work:uid=65532 "$tag" copy-self /work/schulkern > "$out/image-run.log" 2>&1 || rc=$?
if [ "$rc" -ne 0 ] || ! grep -q 'schulkern copy-self: [0-9]* bytes copied' "$out/image-run.log"; then
  cat "$out/image-run.log"
  echo "image: copy-self failed with a read-only root file system (exit $rc)"
  exit 1
fi
echo "image: $tag runs (refuses a missing configuration by name; copy-self works read-only); build $build_id"
echo "image: tag $tag id $(docker image inspect "$tag" --format '{{.Id}}')"
