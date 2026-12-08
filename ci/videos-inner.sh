#!/bin/sh
# The part of ci/videos.sh that runs inside the toolchain container: builds the frontend and the test
# build once, then runs the project `video` once per locale (e2e/fixtures/video.ts).
set -eu
cd "$(dirname "$0")/.."
sh ci/npm-install.sh > /dev/null
echo "videos: building the frontend"
npm run --silent build -w frontend > /dev/null
cd e2e
for locale in "$@"; do
  echo "videos: recording the journeys in $locale"
  rc=0
  # One worker: the slowed-down browsers of several workers would compete for the CPU and the
  # recordings would stutter. The test build without the race detector, like ci/profile.sh.
  SCHULKERN_VIDEO_LOCALE="$locale" SCHULKERN_E2E_RACE=0 SCHULKERN_E2E_BINARY="$PWD/.bin/schulkern-e2e-video" \
    npx playwright test --project=video --workers=1 --reporter=list || rc=$?
  # In de-CH the assertions are hard and every test must pass: a failed test is a broken video. In
  # the other locales the German texts of the assertions fail softly (fixtures/video.ts), so their
  # result says nothing about the video; ci/videos.mjs checks that every video has a length.
  if [ "$rc" -ne 0 ] && [ "$locale" = de-CH ]; then
    echo "videos: a journey test failed in de-CH; its video would show a broken journey"
    exit "$rc"
  fi
done
