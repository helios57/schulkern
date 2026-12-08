#!/bin/sh
# Installs the repository's git hooks (ci/hooks): the privacy check of the staged diff (pre-commit) and of the message (commit-msg), AGENTS.md §9.
# Once per clone; worktrees share the setting.
set -eu
cd "$(dirname "$0")/.."
git config core.hooksPath ci/hooks
echo "git hooks: core.hooksPath = ci/hooks (pre-commit and pre-merge-commit: the staged diff; commit-msg: the message)"
