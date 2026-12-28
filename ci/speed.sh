#!/bin/sh
# Measures the server on a school of about 550 children (#563): every reading RPC, twenty people at once, a day and a night of jobs.
# It judges nothing. The results go to ci/.out/speed/ (git-ignored) or the directory SPEED_OUT inside the repository:
#
#   calls.md         every call as the people who may ask: time, statements, time in the database, bytes; the slowest first
#   statements.txt   what the slow calls ask the database
#   morning.txt      twenty people who open their start page in the same moment
#   night.txt        the jobs, hour by hour
#
#   sh ci/speed.sh                       everything
#   sh ci/speed.sh 'GetTeacherWeek|...'  only the RPCs whose name matches
#
# At the end it prints the difference to ci/speed-baseline.tsv (ci/speed-compare.sh).
#
# With SPEED_ANSWERS=1 every answer goes to answers.txt too, to compare two versions of the program. Both need the same migrations (and the same example data):
# another migration builds another school with other IDs, so check out only the Go files of the other version. A SQL function that a migration replaces is then
# the same in both runs and needs a comparison of its own. What a run makes new differs always: IDs of sessions and log entries, keys, ports, and the order in
# which the third column names the fields.
#
# The school is built once and kept (testfx.DerivedTemplate) until the migrations or the example data of the fixture change.
set -eu
cd "$(dirname "$0")/.."
. ci/compose.sh
out=${SPEED_OUT:-ci/.out/speed}
mkdir -p "$out"
start_run
$compose run --rm -T -w /work/backend -e "SCHULKERN_SPEED_ONLY=${1:-}" -e "SCHULKERN_SPEED_OUT=/work/$out" -e "SCHULKERN_SPEED_ANSWERS=${SPEED_ANSWERS:-}" dev \
  go test -tags e2e -run '^$' -bench '^BenchmarkSchool$' -benchtime 1x -timeout 30m ./cmd/schulkern-e2e/server
sh ci/speed-compare.sh "$out/calls.md"
