#!/bin/sh
# Removes what the gates keep in Docker between runs.
#
#   ci/clean.sh           this working copy: the containers, the network and the volumes of its
#                         compose project (database, node_modules, Angular cache). The next
#                         ci/gates.sh starts from nothing (and installs the dependencies again).
#   ci/clean.sh --stale   the same for every compose project "schulkern-…" whose working copy no
#                         longer exists: a deleted checkout or git worktree. Where a project comes
#                         from is read from its containers (the compose label
#                         com.docker.compose.project.working_dir) and from the volume
#                         <project>_working_copy that ci/compose.sh labels with the path.
#
# Never touched: the two caches all working copies share (schulkern_go_mod, schulkern_cache), the
# toolchain image, a project that is not named "schulkern-…", a project whose working copy exists
# or cannot be judged from this shell (a path of another system, no record of the path).
set -eu
cd "$(dirname "$0")/.."
. ci/compose.sh

case "${1:-}" in
  "" | --stale) ;;
  *)
    echo "usage: ci/clean.sh [--stale]" >&2
    exit 2
    ;;
esac

# remove_project <name>: by its labels, without a compose file (the file of a deleted working copy is gone).
remove_project() {
  case "$1" in
    schulkern-*) ;;
    *)
      echo "ci/clean.sh: \"$1\" is not a schulkern-… project; left alone" >&2
      return 1
      ;;
  esac
  containers=$(docker ps -aq --filter "label=com.docker.compose.project=$1")
  # shellcheck disable=SC2086 # a list of IDs
  [ -z "$containers" ] || docker rm -f -v $containers > /dev/null
  networks=$(docker network ls -q --filter "label=com.docker.compose.project=$1")
  # shellcheck disable=SC2086
  [ -z "$networks" ] || docker network rm $networks > /dev/null
  volumes=$(
    docker volume ls -q --filter "label=com.docker.compose.project=$1"
    docker volume ls -q --filter "label=schulkern.project=$1"
  )
  for volume in $volumes; do
    case "$volume" in
      # The shared caches belong to no project (compose never labels an external volume); named
      # here so that no change of that can ever remove them.
      schulkern_go_mod | schulkern_cache) continue ;;
    esac
    docker volume rm "$volume" > /dev/null
  done
}

# is_there <path as its host wrote it>: 0 it exists, 1 it is gone, 2 this shell cannot tell.
is_there() {
  path=$1
  case "$path" in
    [A-Za-z]:[\\/]*)
      # A Windows path: Git Bash knows it; WSL sees the drive under /mnt.
      if command -v cygpath > /dev/null 2>&1; then
        path=$(cygpath -u "$path")
      else
        drive=$(printf '%s' "$path" | cut -c1 | tr '[:upper:]' '[:lower:]')
        [ -d "/mnt/$drive" ] || return 2
        path="/mnt/$drive/$(printf '%s' "$path" | cut -c4- | tr '\\' '/')"
      fi
      ;;
    /*)
      # A path of Linux or WSL means nothing to Git Bash.
      case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*) return 2 ;; esac
      ;;
    *) return 2 ;;
  esac
  [ -d "$path" ]
}

if [ "${1:-}" != "--stale" ]; then
  others=$(docker ps -q --filter "label=com.docker.compose.project=$project" --filter "label=com.docker.compose.service=dev")
  if [ -n "$others" ]; then
    echo "ci/clean.sh: a run of the compose project $project is under way; nothing removed" >&2
    exit 1
  fi
  case "$project" in
    schulkern-*) ;;
    *)
      echo "ci/clean.sh: the compose project \"$project\" is not named schulkern-…; nothing removed" >&2
      exit 1
      ;;
  esac
  # The containers, the network and the volumes the compose file declares (never the external
  # caches), then what is left under the project's labels: the record of the working copy.
  $compose down -v --remove-orphans
  remove_project "$project"
  echo "ci/clean.sh: removed the compose project $project of this working copy; the shared caches stay"
  exit 0
fi

# compose.sh has just recorded this working copy; it is not stale.
names=$(
  {
    docker ps -a --filter "label=com.docker.compose.project" --format '{{.Label "com.docker.compose.project"}}'
    docker network ls --filter "label=com.docker.compose.project" --format '{{.Label "com.docker.compose.project"}}'
    docker volume ls --filter "label=com.docker.compose.project" --format '{{.Label "com.docker.compose.project"}}'
    docker volume ls --filter "label=schulkern.project" --format '{{.Label "schulkern.project"}}'
  } | sort -u
)
removed=0
for name in $names; do
  case "$name" in
    schulkern-*) ;;
    *) continue ;;
  esac
  [ "$name" != "$project" ] || continue
  # One path per line; a path may hold spaces.
  dirs=$(
    {
      docker ps -a --filter "label=com.docker.compose.project=$name" --format '{{.Label "com.docker.compose.project.working_dir"}}'
      docker volume ls --filter "label=schulkern.project=$name" --format '{{.Label "schulkern.working_dir"}}'
    } | sort -u | sed '/^$/d'
  )
  if [ -z "$dirs" ]; then
    echo "ci/clean.sh: $name: nothing records its working copy; left alone (to remove it: COMPOSE_PROJECT_NAME=$name sh ci/clean.sh)"
    continue
  fi
  verdict=gone
  kept=""
  old_ifs=$IFS
  IFS='
'
  for dir in $dirs; do
    rc=0
    is_there "$dir" || rc=$?
    case "$rc" in
      0) verdict=there kept=$dir ;;
      2) [ "$verdict" = there ] || { verdict=unknown kept=$dir; } ;;
    esac
  done
  IFS=$old_ifs
  case "$verdict" in
    there) echo "ci/clean.sh: $name: its working copy exists ($kept); left alone" ;;
    unknown) echo "ci/clean.sh: $name: this shell cannot tell whether $kept exists; left alone" ;;
    gone)
      running=$(docker ps -q --filter "label=com.docker.compose.project=$name" --filter "label=com.docker.compose.service=dev")
      if [ -n "$running" ]; then
        echo "ci/clean.sh: $name: a run is under way; left alone"
        continue
      fi
      remove_project "$name"
      removed=$((removed + 1))
      echo "ci/clean.sh: $name: removed (its working copy is gone: $(printf '%s' "$dirs" | tr '\n' ' '))"
      ;;
  esac
done
echo "ci/clean.sh: removed $removed stale compose projects; the shared caches stay"
