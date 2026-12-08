#!/bin/sh
# Prints the staged diff with the arguments of ci/staged-diff.args, the same ones that
# `ci/check-privacy.mjs --staged` runs (the pre-commit hook pipes this into a container without git).
set -eu
dir=$(dirname "$0")
set --
while IFS= read -r arg; do
  [ -n "$arg" ] && set -- "$@" "$arg"
done < "$dir/staged-diff.args"
exec git "$@"
