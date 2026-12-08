#!/bin/sh
# How-to videos of the user journeys (PLAN V1, OPERATIONS-AND-DEPLOYMENT §4.10): runs the tagged
# journey tests in the Playwright project `video` once per locale and writes one video per journey
# and locale with WebVTT subtitles:
#
#   videos/<locale>/UJ-xx-<slug>.webm   the tests of the journey, one after the other
#   videos/<locale>/UJ-xx-<slug>.vtt    the step and the screen as subtitles (English for now)
#
#   sh ci/videos.sh                  all four locales
#   sh ci/videos.sh de-CH fr-CH      some
#
# Host requirements: Docker and a POSIX shell. The tests run in the toolchain container next to the
# working copy's PostgreSQL and Mailpit (ci/compose.sh); the videos are cut and joined in the same
# image plus ffmpeg (ci/videos/Dockerfile). No gate: the gates never run the project `video`.
set -eu
cd "$(dirname "$0")/.."
. ci/compose.sh
build_toolchain

[ $# -gt 0 ] || set -- de-CH fr-CH it-CH en
for locale in "$@"; do
  case "$locale" in
    de-CH | fr-CH | it-CH | en) ;;
    *) echo "videos: unknown locale \"$locale\" (de-CH, fr-CH, it-CH, en)" >&2; exit 2 ;;
  esac
done

# The builder of the Docker context itself (docker driver, named like the context) sees the local
# toolchain tag; a docker-container builder, such as the one setup-buildx-action makes the default
# in CI, would try to pull it.
if ! docker build --builder "$(docker context show)" -q -t schulkern-videos:local ci/videos > ci/.videos-build.log 2>&1; then
  cat ci/.videos-build.log
  rm -f ci/.videos-build.log
  exit 1
fi
rm -f ci/.videos-build.log

if [ -n "$git_common" ]; then
  gitargs="-v $git_common:/gitcommon -e GIT_DIR=/gitcommon/worktrees/$git_worktree -e GIT_WORK_TREE=/work"
else
  gitargs=""
fi
status=0
start_run
# shellcheck disable=SC2086 # gitargs is a list of words
$compose run --rm -T $gitargs dev sh ci/videos-inner.sh "$@" || status=$?
stop_services
[ "$status" -eq 0 ] || exit "$status"

root=$(pwd -W 2> /dev/null || pwd)
for locale in "$@"; do
  docker run --rm --user "$(id -u):$(id -g)" -v "$root:/work" -w /work schulkern-videos:local \
    node ci/videos.mjs "$locale"
done
