#!/bin/sh
# Judges the file system of the release image (gate "image", ci/gates.sh; AGENTS.md §4, §10):
#   - it holds exactly the release binary /schulkern, the CA bundle and the empty /tmp (FROM scratch:
#     no shell, no schulkern-e2e, nothing else);
#   - the binary has no test build in it and no profiling endpoint;
#   - the binary is built like the one the other gates judge (ci/check-release-build.sh);
#   - the user is numeric and not root;
#   - the files together are smaller than the budget (ci/budgets.json binaryBytes, the same limit as for the binary).
#
#   sh ci/check-image.sh <rootfs.tar> <user> <budget in bytes>
# The tar is `docker export` of a container of the image; Docker adds its own mount points
# (.dockerenv, dev/, proc/, sys/, etc/hosts …), which are left out. Exit 1 on a finding.
set -eu
tarfile=$1
user=$2
budget=$3
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT INT TERM
bad=0

tar -tf "$tarfile" | sed -e 's|^\./||' -e 's|/$||' | grep -v '^$' | sort -u > "$work/all.txt"
[ -s "$work/all.txt" ] || { echo "image: not measured: the image holds no file"; exit 2; }
# Docker's own entries of every container.
grep -vxE '\.dockerenv|dev|dev/.*|proc|sys|etc|etc/hostname|etc/hosts|etc/mtab|etc/resolv\.conf' "$work/all.txt" > "$work/files.txt" || true
printf '%s\n' etc/ssl etc/ssl/certs etc/ssl/certs/ca-certificates.crt schulkern tmp | sort > "$work/want.txt"
if ! cmp -s "$work/files.txt" "$work/want.txt"; then
  echo "image: it must hold exactly /schulkern, the CA bundle and /tmp; it differs:"
  diff "$work/want.txt" "$work/files.txt" | sed -n 's/^[<>] /  /p' || true
  bad=1
fi
if grep -q 'schulkern-e2e' "$work/all.txt"; then
  echo "image: it holds the test build schulkern-e2e"
  bad=1
fi

mkdir "$work/root"
# Docker's own entries are left out (a symlink like etc/mtab cannot be made everywhere).
tar -xf "$tarfile" -C "$work/root" --exclude='*etc/mtab' --exclude='*dev/*' --exclude='*.dockerenv'
[ -s "$work/root/schulkern" ] || { echo "image: not measured: no /schulkern"; exit 2; }
# Strings that only the test build or a profiling endpoint carries.
if grep -a -q -E 'SCHULKERN_E2E_NOW|SCHULKERN_TEST_DB_URL|/debug/pprof|net/http/pprof|schulkern-e2e' "$work/root/schulkern"; then
  echo "image: the binary carries the test build or a profiling endpoint ($(grep -a -o -E 'SCHULKERN_E2E_NOW|SCHULKERN_TEST_DB_URL|/debug/pprof|net/http/pprof|schulkern-e2e' "$work/root/schulkern" | sort -u | tr '\n' ' '))"
  bad=1
fi
sh "$(dirname "$0")/check-release-build.sh" "$work/root/schulkern" || bad=1

case "$user" in
  '' | 0 | 0:* | root | root:*)
    echo "image: the user must be numeric and not root (is \"$user\")"
    bad=1
    ;;
  *[!0-9:]*)
    echo "image: the user must be numeric (is \"$user\")"
    bad=1
    ;;
esac

size=0
for f in schulkern etc/ssl/certs/ca-certificates.crt; do
  if [ -f "$work/root/$f" ]; then size=$((size + $(wc -c < "$work/root/$f"))); fi
done
if [ "$size" -ge "$budget" ]; then
  echo "image: $size bytes, the budget is $budget"
  bad=1
fi
[ "$bad" -eq 0 ] || exit 1
echo "image: ok ($size bytes of files, budget $budget; /schulkern, the CA bundle and /tmp only; user $user; no test build, no pprof)"
