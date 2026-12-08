#!/bin/sh
# Profiles a slice (AGENTS.md §10 "Profile every slice"): runs the journey tests against the test
# build with profiling on and writes everything to ci/.out/profile/ (git-ignored):
#
#   summary.txt        the numbers of this run next to ci/profile-baseline.tsv
#   cpu.txt allocs.txt heap.txt   top entries of the merged Go profiles (cpu.pprof etc. for go tool pprof)
#   sql.txt            the slowest SQL statements with their plans
#   screens.tsv        per screen: transferred bytes, requests, load timings
#   traces/            Chromium performance traces, one per test with a page
#   tests.tsv rss.tsv  duration of every test, idle memory of every server process
#
#   ci/profile.sh                          the whole suite
#   ci/profile.sh journeys/UJ-01           only some tests (arguments go to Playwright)
#   ci/profile.sh --write-baseline         also rewrite ci/profile-baseline.tsv (orchestrator, at the end of a slice)
set -eu
cd "$(dirname "$0")/.."
. ci/compose.sh
build_toolchain

status=0
start_run
$compose run --rm -T dev sh ci/profile-inner.sh "$@" || status=$?
stop_services
exit $status
