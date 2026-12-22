#!/bin/sh
# The release binary links no template package (text/template and html/template keep every exported method of every type, 5 MB): judged by
# what `go list` names for cmd/schulkern, with the tag of the release. Exit 1 on a finding.
set -eu
cd "$(dirname "$0")/../backend"
linked=$(go list -tags grpcnotrace -deps ./cmd/schulkern)
[ -n "$linked" ] || { echo "release binary: not measured: go list named no package"; exit 1; }
if echo "$linked" | grep -E '^(text|html)/template$'; then
  echo "the release binary links the template packages above; write the text with fmt and html.EscapeString"
  exit 1
fi
