#!/bin/sh
# Installs the repository's git hooks (ci/hooks): the pre-commit privacy check (AGENTS.md §9).
# Once per clone; worktrees share the setting.
set -eu
cd "$(dirname "$0")/.."
git config core.hooksPath ci/hooks
echo "git hooks: core.hooksPath = ci/hooks (pre-commit: the privacy check of the staged diff)"
