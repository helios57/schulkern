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
#   stop_services     removes the containers and the network of the project (PostgreSQL, Mailpit),
#                     unless another run of the project still needs them; the volumes stay.
#                     ci/clean.sh removes the volumes too, and the projects of working copies
#                     that no longer exist
#   COMPOSE_PROJECT_NAME, project
#                     the compose project of this working copy (exported, so every docker compose
#                     call of the caller uses it)
#
# Git Bash would rewrite /work/... arguments into Windows paths.
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'
compose="docker compose --progress=quiet -f deploy/compose.yaml"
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
stop_services() {
  others=$(docker ps -q --filter "label=com.docker.compose.project=$project" --filter "label=com.docker.compose.service=dev" 2>/dev/null || true)
  if [ -n "$others" ]; then
    echo "ci: another run of the compose project $project is under way; PostgreSQL and Mailpit stay up for it"
    return 0
  fi
  $compose down --remove-orphans > /dev/null 2>&1 || true
}
