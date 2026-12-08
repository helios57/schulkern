#!/bin/sh
# The gitleaks scan of the working tree allowlists other worktrees and local gate logs
# (.gitleaks.toml). That is safe only while no such path is tracked: a tracked one would be
# committed unscanned. Run in the repository root.
set -eu
# -z and quotepath=false: a path with a non-ASCII letter is listed as it is, not quoted and escaped.
tracked=$(git -c core.quotepath=false ls-files -z | tr '\0' '\n' | grep -E '(^|/)\.worktrees/|(^|/)gates-[^/]*\.log$' || true)
if [ -n "$tracked" ]; then
  echo "gitleaks: tracked files in locations the scan allowlists (.worktrees/, gates-*.log):"
  echo "$tracked"
  exit 1
fi
