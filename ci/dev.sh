#!/bin/sh
# Runs one command in the toolchain container: ci/dev.sh go test ./...   (working directory: /work)
# Set DEV_WORKDIR to run elsewhere: DEV_WORKDIR=/work/backend ci/dev.sh go vet ./...
set -eu
cd "$(dirname "$0")/.."
# Git Bash would rewrite /work/... arguments into Windows paths.
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'
exec docker compose --progress=quiet -f deploy/compose.yaml run --rm -T -w "${DEV_WORKDIR:-/work}" dev "$@"
