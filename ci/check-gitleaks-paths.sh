#!/bin/sh
# The gitleaks scan of the working tree allowlists other worktrees and local gate logs
# (.gitleaks.toml). That is safe only while no such path is tracked: a tracked one would be
# committed unscanned. Run in the repository root.
set -eu
tracked=$(git ls-files | grep -E '(^|/)\.worktrees/|(^|/)gates-[^/]*\.log$' || true)
if [ -n "$tracked" ]; then
  echo "gitleaks: tracked files in locations the scan allowlists (.worktrees/, gates-*.log):"
  echo "$tracked"
  exit 1
fi
