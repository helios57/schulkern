#!/bin/sh
# Regenerates docs/making-of/PROMPTS.md from the Claude Code session transcripts (docs/making-of/README.md).
#
#   sh ci/making-of.sh <transcript-dir> <denylist>
#
# <transcript-dir>: the project's transcript folder of Claude Code (~/.claude/projects/<project>/),
# mounted read-only. <denylist>: the redaction patterns, kept outside the repository. Runs
# ci/making-of.mjs in the Node image that ci/toolchain/Dockerfile pins; nothing on the host but
# Docker, git and a POSIX shell.
set -eu
if [ $# -ne 2 ] || [ ! -d "$1" ] || [ ! -f "$2" ]; then
  echo "usage: sh ci/making-of.sh <transcript-dir> <denylist>" >&2
  exit 2
fi
transcripts=$(cd "$1" && { pwd -W 2> /dev/null || pwd; })
denylist=$(cd "$(dirname "$2")" && { pwd -W 2> /dev/null || pwd; })/$(basename "$2")
cd "$(dirname "$0")/.."
root=$(pwd -W 2> /dev/null || pwd)
# Git Bash would rewrite the container paths into Windows paths.
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'
node_image=$(sed -n 's/^FROM \(node:[^ ]*\) AS node$/\1/p' ci/toolchain/Dockerfile)
[ -n "$node_image" ] || { echo "making-of: no Node image in ci/toolchain/Dockerfile" >&2; exit 1; }

gitlog=ci/.making-of-git.tsv
trap 'rm -f "$gitlog"' EXIT
git log --reverse --format='%cI%x09%h%x09%s' > "$gitlog"

docker run --rm --user "$(id -u):$(id -g)" \
  -v "$root:/work" -w /work \
  -v "$transcripts:/transcripts:ro" \
  -v "$denylist:/denylist.txt:ro" \
  "$node_image" node ci/making-of.mjs /transcripts /denylist.txt --git-log "$gitlog"
