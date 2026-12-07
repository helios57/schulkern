#!/bin/sh
# A migration never changes once it is rolled out (AGENTS.md §5 and §10): the runner stores
# checksums, and an installation that has applied the old text would refuse to start. Every .sql
# file of backend/migrations that the last rolled-out tag (v*) holds must be unchanged in the
# working tree: not edited, not renamed, not deleted. New files are fine.
#
#   sh ci/check-migrations.sh [repository root]
set -eu
cd "${1:-$(dirname "$0")/..}"
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
# Plain commands: a git that fails (no repository, a worktree without its git directory) fails the check.
git rev-parse --git-dir > /dev/null
git tag --list 'v[0-9]*' --sort=-v:refname > "$tmp"
tag=$(head -n 1 "$tmp")
if [ -z "$tag" ]; then
  echo "migrations: skipped (declared): no rolled-out tag (v*) exists yet; from the first one on, its migrations may not change"
  exit 0
fi
git ls-tree -r --name-only "$tag" -- backend/migrations > "$tmp"
rolled_out=$(grep -c '\.sql$' "$tmp") || [ $? -eq 1 ]
git diff --no-renames --name-status "$tag" -- backend/migrations > "$tmp"
changed=$(awk '$1 != "A" && /\.sql$/' "$tmp")
if [ -n "$changed" ]; then
  echo "migrations: these migrations are in the rolled-out tag $tag and differ now (M changed, D deleted or renamed):"
  echo "$changed"
  echo "migrations: add a new migration instead"
  exit 1
fi
echo "migrations: ok (the $rolled_out migrations of the rolled-out tag $tag are unchanged)"
