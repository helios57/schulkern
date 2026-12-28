#!/bin/sh
# Compares a calls.md of ci/speed.sh with ci/speed-baseline.tsv and prints the difference. It judges nothing and always ends well.
#
#   sh ci/speed-compare.sh <calls.md>            the difference
#   sh ci/speed-compare.sh --write <calls.md>    takes the measured values as the new baseline (the header stays: give it the new day)
set -eu
base="$(dirname "$0")/speed-baseline.tsv"
# call, as, median, statements of a calls.md
values() { awk -F'|' '$2 ~ /\// && NF > 7 { for (i = 2; i <= 6; i++) gsub(/^ +| +$/, "", $i); print $2 "\t" $3 "\t" $4 "\t" $6 }' "$1"; }
if [ "$1" = --write ]; then
  { sed -n '/^#/p;/^call	/p' "$base"; values "$2" | LC_ALL=C sort; } > "$base.new"
  mv "$base.new" "$base"
  exit 0
fi
values "$1" | awk -F'\t' '
  NR == FNR { if ($0 !~ /^#/ && $1 != "call") { ms[$1 FS $2] = $3; st[$1 FS $2] = $4; n++ } next }
  { k = $1 FS $2; seen++
    if (!(k in ms)) { new = new sprintf("  new         %8.1f ms %5d statements  %s as %s\n", $3, $4, $1, $2); next }
    both++; was += ms[k]; is += $3; d = $3 - ms[k]
    s = $4 - st[k]
    if (s > 2 || s < -2 || (d > 5 || d < -5) && ($3 > 1.3 * ms[k] || ms[k] > 1.3 * $3))
      out = out sprintf("  %8.1f -> %8.1f ms %5d -> %5d statements  %s as %s\n", ms[k], $3, st[k], $4, $1, $2) }
  END { printf "against ci/speed-baseline.tsv: %d of %d calls, together %.0f ms, now %.0f ms\n", both, n, was, is
        if (out == "") print "  no call differs by a third and 5 ms, or in more than two statements"; else printf "%s", out
        printf "%s", new }' "$base" -
