# Shared by ci/gates.sh, ci/dev.sh and ci/profile.sh; sourced from the repository root, never run.
#
#   compose           the docker compose command for deploy/compose.yaml
#   build_toolchain   builds the toolchain image (prints the build log only when it fails)
#   git_common, git_worktree
#                     set in a git worktree, where .git is a file that points at
#                     <main checkout>/.git/worktrees/<name>: a host path the container does not have.
#                     The caller mounts the common git directory and tells git where it is:
#                       -v "$git_common:/gitcommon" -e "GIT_DIR=/gitcommon/worktrees/$git_worktree" -e GIT_WORK_TREE=/work
#                     Without that every git command in the container fails, and a gate that reads
#                     git (generated code, migrations, the secret scan of the history) has nothing to judge.
#   start_run         records this run, just before `$compose run`, so that a stop_services of
#                     another run in the same working copy leaves the services up
#   stop_services     removes the containers and the network of the project (PostgreSQL, Mailpit),
#                     unless another run of the project still needs them; the volumes stay.
#                     ci/clean.sh removes the volumes too, and the projects of working copies
#                     that no longer exist
#   SCHULKERN_CPUSET  the processor threads of the services and the runs (deploy/compose.yaml); empty for all
#   COMPOSE_PROJECT_NAME, project
#                     the compose project of this working copy (exported, so every docker compose
#                     call of the caller uses it)
#
# Git Bash would rewrite /work/... arguments into Windows paths.
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'
compose="docker compose --progress=quiet -f deploy/compose.yaml"
# On a developer machine the services and the runs of a working copy get the first half of the processor threads (AGENTS.md §9 *Environment*), so
# nproc in the container says half too and the journeys start half as many workers (e2e/playwright.config.ts). SCHULKERN_CPUSET overrides it ("0-3"; "all" for every thread); in CI
# nothing is limited. Working copies share the same half, so several runs together stay below it too.
if [ -z "${SCHULKERN_CPUSET:-}" ] && [ -z "${CI:-}" ]; then
  threads=$(docker info --format '{{.NCPU}}' 2> /dev/null || true)
  case "$threads" in
    '' | *[!0-9]* | 0 | 1) ;;
    *) SCHULKERN_CPUSET="0-$((threads / 2 - 1))" ;;
  esac
fi
if [ "${SCHULKERN_CPUSET:-}" = all ]; then SCHULKERN_CPUSET=""; fi
export SCHULKERN_CPUSET="${SCHULKERN_CPUSET:-}"
# Every working copy is a compose project of its own: its own PostgreSQL, Mailpit, node_modules and
# database volume, so the gates of two checkouts or worktrees on one machine never meet. The name
# is "schulkern-" and a checksum of the path of the repository root; an explicit
# COMPOSE_PROJECT_NAME wins. The path is normalised first, so that Git Bash, WSL and a Windows
# path name one checkout alike: C:/workspace/Schulkern, /c/workspace/Schulkern and
# /mnt/c/workspace/Schulkern all become /c/workspace/schulkern (a drive path is lower-cased,
# Windows ignores case; a Linux path is taken as it is).
project_name() {
  root=$(pwd -P | sed -e 's|\\|/|g' -e 's|^\([A-Za-z]\):/|/\1/|' -e 's|^/mnt/\([A-Za-z]\)/|/\1/|')
  case "$root" in
    /[A-Za-z]/*) root=$(printf '%s' "$root" | tr '[:upper:]' '[:lower:]') ;;
  esac
  printf 'schulkern-%08x\n' "$(printf '%s' "$root" | cksum | cut -d' ' -f1)"
}
if [ -z "${COMPOSE_PROJECT_NAME:-}" ]; then
  COMPOSE_PROJECT_NAME=$(project_name)
fi
export COMPOSE_PROJECT_NAME
project=$COMPOSE_PROJECT_NAME

# The caches every project shares (deploy/compose.yaml declares them external): the Go module cache
# and /cache (Go build cache, npm download cache). Both are safe for concurrent use and hold nothing
# of a checkout. Created here, because compose does not create external volumes.
for volume in schulkern_go_mod schulkern_cache; do
  docker volume create "$volume" > /dev/null
done

# Where the project comes from, for ci/clean.sh --stale: once the containers are removed
# (stop_services), nothing of a project names its working copy any more; compose labels its
# containers with it (com.docker.compose.project.working_dir), not its volumes. So an empty
# volume carries the path, in the form the host knows (pwd -W: the Windows form in Git Bash).
# Only for the names ci/clean.sh ever removes.
case "$project" in
  schulkern-*)
    docker volume create --label "schulkern.project=$project" \
      --label "schulkern.working_dir=$(pwd -W 2> /dev/null || pwd -P)" "${project}_working_copy" > /dev/null
    ;;
esac

git_common=""
git_worktree=""
if [ -f .git ]; then
  gitdir=$(sed -n 's/^gitdir: //p' .git)
  if [ -n "$gitdir" ] && [ -f "$gitdir/commondir" ]; then
    git_worktree=$(basename "$gitdir")
    # pwd -W: the Windows form of the path in Git Bash, which Docker Desktop mounts.
    git_common=$(cd "$gitdir" && cd "$(cat commondir)" && { pwd -W 2>/dev/null || pwd; })
  else
    echo "ci: .git is a file but names no git worktree; the gates that read git will fail" >&2
  fi
fi

build_toolchain() {
  if ! docker compose --progress=plain -f deploy/compose.yaml build dev > ci/.build.log 2>&1; then
    cat ci/.build.log
    rm -f ci/.build.log
    return 1
  fi
  rm -f ci/.build.log
}

# The services hold only disposable test data. `down` removes their containers and the network, so
# a working copy that is deleted afterwards leaves no container behind; the volumes (database,
# node_modules, Angular cache) stay for the next run, and ci/clean.sh removes them. A second run in
# the same working copy (ci/dev.sh or ci/profile.sh next to the gates) uses the same services:
# while one of its toolchain containers is up, they stay up. Another working copy has its own.
# That is all the two runs are kept apart in: ci/profile.sh builds its test build to a path of its
# own (no race detector; ci/profile-inner.sh), but both build the frontend into backend/web/dist.
#
# A run is a container of `compose run` (the label oneoff): the toolchain image carries the labels
# of the project that built it last, so a plain `docker run schulkern-toolchain:local` looks like
# the service "dev" of that project and is no run.
#
# Starting and stopping exclude each other: a run that starts while another one stops would lose
# PostgreSQL between the look and the `down`. So a run records itself (start_run, a file named by
# its process ID) before it starts its container, and stop_services looks and removes under the
# same lock. The lock is a directory, held for seconds, with the process ID of its holder in the
# file "pid". A holder that ends while it holds the lock releases it (the trap); the lock of one
# that was killed outright names a dead process and is taken over at once. Taking over does not
# remove the directory (a second waiter could then remove the lock of the first): the waiter that
# makes the directory "takeover" in it, and still finds the dead holder named, writes its own
# process ID. A lock that names nobody for some seconds (its holder was killed before it wrote the
# file) is taken over the same way, and one that is still there after two minutes is removed.
# Where no lock can be made, the scripts go on without one.
run_dir="${TMPDIR:-/tmp}/$project.runs"
lock_held=""
lock_services() {
  waited=0
  unnamed=0
  told=""
  until mkdir "$run_dir.lock" 2> /dev/null; do
    if [ ! -d "$run_dir.lock" ]; then
      # Released between the two looks, or no lock can be made here: a second try tells which.
      if mkdir "$run_dir.lock" 2> /dev/null; then break; fi
      [ -d "$run_dir.lock" ] || return 0
    fi
    holder=$(cat "$run_dir.lock/pid" 2> /dev/null || true)
    if [ -n "$holder" ]; then unnamed=0; else unnamed=$((unnamed + 1)); fi
    if { [ -n "$holder" ] && ! kill -0 "$holder" 2> /dev/null; } || [ "$unnamed" -gt 5 ]; then
      if mkdir "$run_dir.lock/takeover" 2> /dev/null; then
        if [ "$(cat "$run_dir.lock/pid" 2> /dev/null || true)" = "$holder" ]; then
          echo "$$" > "$run_dir.lock/pid"
          rmdir "$run_dir.lock/takeover" 2> /dev/null || true
          hold_services
          return 0
        fi
        rmdir "$run_dir.lock/takeover" 2> /dev/null || true
      fi
    fi
    if [ -z "$told" ]; then
      echo "ci: waiting for the lock of the compose project $project ($run_dir.lock, held by process ${holder:-unknown})" >&2
      told=1
    fi
    if [ "$waited" -ge 120 ]; then
      rm -rf "$run_dir.lock"
      waited=0
    else
      sleep 1
      waited=$((waited + 1))
    fi
  done
  echo "$$" > "$run_dir.lock/pid"
  hold_services
}
# The lock is held: a run that ends or is interrupted now releases it on its way out.
hold_services() {
  lock_held=1
  trap 'unlock_services' EXIT
  trap 'unlock_services; exit 130' INT
  trap 'unlock_services; exit 143' TERM
}
unlock_services() {
  [ -n "$lock_held" ] || return 0
  lock_held=""
  trap - EXIT INT TERM
  rm -f "$run_dir.lock/pid"
  # A waiter that is just looking whether to take over holds the directory for a moment.
  rmdir "$run_dir.lock" 2> /dev/null || { sleep 1; rmdir "$run_dir.lock" 2> /dev/null || true; }
}
# Prints the runs that have recorded themselves and still live; the record of a dead one is removed.
recorded_runs() {
  for run in "$run_dir"/*; do
    [ -e "$run" ] || continue
    if kill -0 "${run##*/}" 2> /dev/null; then echo "$run"; else rm -f "$run"; fi
  done
}
# Call it just before `$compose run`.
start_run() {
  lock_services
  recorded_runs > /dev/null
  { mkdir -p "$run_dir" && : > "$run_dir/$$"; } 2> /dev/null || true
  unlock_services
}
stop_services() {
  lock_services
  rm -f "$run_dir/$$"
  others=$(docker ps -q --filter "label=com.docker.compose.project=$project" --filter "label=com.docker.compose.service=dev" --filter "label=com.docker.compose.oneoff=True" 2>/dev/null || true)
  others="$others$(recorded_runs)"
  if [ -n "$others" ]; then
    echo "ci: another run of the compose project $project is under way; PostgreSQL and Mailpit stay up for it"
  else
    $compose down --remove-orphans > /dev/null 2>&1 || true
  fi
  unlock_services
}
