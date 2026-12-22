#!/bin/sh
# The smoke test of deploy/compose.production.yaml (the school's own server): the release image
# with PostgreSQL, bootstrap, init, the K2 and K4 smoke (backend/tools/rehearsalsmoke), a backup,
# the restore test, a full restore into a new database and the smoke again. Host requirements:
# Docker and a POSIX shell. The env file is made here with random values and removed afterwards;
# SCHULKERN_ENV is development, because only there mail to the demo domains reaches Mailpit.
set -eu
cd "$(dirname "$0")/.."
. ci/compose.sh
build_toolchain
image=schulkern:compose-smoke
project=schulkern-compose-smoke
envfile=ci/.out/compose-smoke.env
prod="docker compose --progress=quiet -p $project --env-file $envfile -f deploy/compose.production.yaml -f ci/compose-smoke/mailpit.yaml"
cleanup() {
  $prod down -v --remove-orphans > /dev/null 2>&1 || true
  rm -f "$envfile"
  docker image rm "$image" > /dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM
die() {
  echo "COMPOSE SMOKE FAILED: $*"
  $prod ps -a || true
  $prod logs --tail 30 app bootstrap backup || true
  exit 1
}
rand_hex() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }

sh ci/image.sh "$image"
mkdir -p ci/.out
cat > "$envfile" << EOT
SCHULKERN_IMAGE=$image
SCHULKERN_ENV=development
SCHULKERN_BASE_URL=https://schulkern.smoke.invalid
POSTGRES_PASSWORD=$(rand_hex 24)
SCHULKERN_APP_DB_PASSWORD=$(rand_hex 24)
SCHULKERN_FIELD_KEYS=v1:$(rand_hex 32)
SMTP_HOST=mailpit
SMTP_PORT=1025
SMTP_FROM=schule@demo.schulkern.test
SCHULKERN_OPERATOR_EMAIL=betrieb@demo.schulkern.test
SCHULKERN_PUBLISH=127.0.0.1:0
EOT

echo "=== up ==="
$prod up -d --wait-timeout 180 postgres mailpit app backup || die "up failed"
$prod logs bootstrap copy-self

echo "=== init ==="
$prod run --rm --no-deps app init --school-name Spiel-Schule --admin-email admin@demo.schulkern.test > ci/.out/compose-init.log 2>&1 || { cat ci/.out/compose-init.log; die "init failed"; }
cat ci/.out/compose-init.log
if grep -q -E 'admin@|Spiel-Schule' ci/.out/compose-init.log; then die "the init output shows personal data"; fi

smoke() {
  docker run --rm --network "${project}_default" -v "$(pwd -W 2> /dev/null || pwd -P):/work" \
    -v schulkern_go_mod:/go/pkg/mod -v schulkern_cache:/cache -w /work/backend \
    -e REHEARSAL_URL=http://app:8080 -e REHEARSAL_ORIGIN=https://schulkern.smoke.invalid -e REHEARSAL_MAILPIT=http://mailpit:8025 \
    schulkern-toolchain:local go run ./tools/rehearsalsmoke "$1"
}
echo "=== smoke K2 and K4 ==="
smoke install || die "smoke install"

echo "=== backup and restore test (in the backup service) ==="
$prod exec -T backup /work/schulkern backup --tag smoke || die "backup"
$prod exec -T backup /work/schulkern restore-test || die "restore-test"

echo "=== full restore into a new database ==="
$prod exec -T backup /work/schulkern restore --by smoke --check || die "the backup cannot be restored"
$prod stop app
$prod exec -T postgres psql -q -U postgres -d postgres -c 'DROP DATABASE schulkern WITH (FORCE)' -c 'CREATE DATABASE schulkern' || die "recreate"
$prod run --rm bootstrap || die "bootstrap on the new database"
$prod exec -T backup /work/schulkern restore --by smoke || die "restore"
$prod start app
echo "=== smoke after the restore ==="
smoke restored || die "smoke restored"
echo "COMPOSE SMOKE OK"
