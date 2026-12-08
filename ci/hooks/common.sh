# Shared by the hooks (sourced, never run on its own): the denylist from the environment or the
# developer's file, and the checker on the host's Node or, without Node, in one container of the
# Node image that ci/toolchain/Dockerfile pins (the container needs no git).
root=$(cd "$(dirname "$0")/../.." && { pwd -W 2>/dev/null || pwd; })
list="${HOME:-}/.config/schulkern/making-of-denylist.txt"
if [ -z "${SCHULKERN_PRIVACY_DENYLIST:-}" ] && [ -f "$list" ]; then
  SCHULKERN_PRIVACY_DENYLIST=$(cat "$list")
fi
export SCHULKERN_PRIVACY_DENYLIST="${SCHULKERN_PRIVACY_DENYLIST:-}"

have_node() { command -v node > /dev/null 2>&1; }

# docker_check <checker arguments…>: the checker in the container, its input on stdin; the status
# is the checker's.
docker_check() {
  node_image=$(sed -n 's/^FROM \(node:[^ ]*\) AS node$/\1/p' "$root/ci/toolchain/Dockerfile")
  [ -n "$node_image" ] || { echo "hook: no Node image in ci/toolchain/Dockerfile" >&2; return 1; }
  MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*' docker run --rm -i -e SCHULKERN_PRIVACY_DENYLIST -v "$root/ci:/ci:ro" "$node_image" node /ci/check-privacy.mjs "$@"
}
