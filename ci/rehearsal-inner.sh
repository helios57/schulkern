#!/bin/sh
# The rehearsal inside the runner container (ci/rehearsal.sh): one throwaway kind cluster, the
# manifests of deploy/k8s/base through ci/rehearsal/overlay, and the steps of UJ-12.S1 and S4.
# Every wait has a time limit; the first failure ends the run (the cluster is removed by the caller).
set -eu
CLUSTER=schulkern-rehearsal
NS=schulkern-rehearsal
NODE_IMAGE=kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5
POSTGRES_IMAGE=postgres:18.7@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328
NODE=$CLUSTER-control-plane
ORIGIN=https://schulkern.rehearsal.invalid
OPERATOR=betrieb@demo.schulkern.test
started=$(date +%s)

step() { printf '\n=== %s (%ss) ===\n' "$1" "$(($(date +%s) - started))"; }
die() {
  echo "REHEARSAL FAILED: $*"
  kubectl -n "$NS" get pods -o wide 2> /dev/null || true
  exit 1
}
k() { kubectl -n "$NS" "$@"; }
rand_hex() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }

step "cluster"
kind delete cluster --name "$CLUSTER" > /dev/null 2>&1 || true
kind create cluster --name "$CLUSTER" --image "$NODE_IMAGE" --wait 180s
# The runner joins the cluster's network and talks to the API server by the node's name.
docker network connect kind "$(hostname)" 2> /dev/null || true
kind get kubeconfig --internal --name "$CLUSTER" > /tmp/kubeconfig
export KUBECONFIG=/tmp/kubeconfig
kind load docker-image --name "$CLUSTER" "$IMAGE"
kubectl create namespace "$NS"

step "secrets (random, only in this cluster)"
pg_password=$(rand_hex 24)
app_password=$(rand_hex 24)
k create secret generic schulkern-db-admin \
  --from-literal=POSTGRES_PASSWORD="$pg_password" \
  --from-literal=SCHULKERN_BOOTSTRAP_DB_URL="postgres://postgres:$pg_password@postgres:5432/schulkern?sslmode=disable" > /dev/null
k create secret generic schulkern \
  --from-literal=SCHULKERN_DB_URL="postgres://schulkern_app:$app_password@postgres:5432/schulkern?sslmode=disable" \
  --from-literal=SCHULKERN_FIELD_KEYS="v1:$(rand_hex 32)" \
  --from-literal=SMTP_HOST=mailpit --from-literal=SMTP_PORT=587 --from-literal=SMTP_FROM=schule@demo.schulkern.test \
  --from-literal=SCHULKERN_OPERATOR_EMAIL="$OPERATOR" > /dev/null

step "production refuses to start without SCHULKERN_FIELD_KEYS"
k run refuse --image="$IMAGE" --restart=Never \
  --env=SCHULKERN_ENV=production --env=SCHULKERN_BASE_URL="$ORIGIN" --env=SCHULKERN_DB_URL=postgres://schulkern_app@postgres/schulkern \
  --env=SMTP_HOST=mailpit --env=SMTP_FROM=schule@demo.schulkern.test --env=SCHULKERN_BLOB_DIR=/tmp/blobs \
  --env=SCHULKERN_OPERATOR_EMAIL="$OPERATOR" -- serve > /dev/null
k wait --for=jsonpath='{.status.phase}'=Failed pod/refuse --timeout=180s > /dev/null || die "the pod without field keys did not fail"
k logs refuse | grep -q 'SCHULKERN_FIELD_KEYS is required in production' || die "the refusal does not name SCHULKERN_FIELD_KEYS"
k logs refuse
k delete pod refuse --wait=false > /dev/null

step "apply deploy/k8s/base (overlay ci/rehearsal/overlay)"
kubectl apply -k ci/rehearsal/overlay
k rollout status statefulset/postgres --timeout=300s
k wait --for=condition=complete job/schulkern-bootstrap --timeout=300s || die "bootstrap did not complete"
k logs job/schulkern-bootstrap
k rollout status deployment/schulkern --timeout=300s || die "the app did not become ready"

step "bootstrap again changes nothing"
k delete job schulkern-bootstrap > /dev/null
kubectl apply -k ci/rehearsal/overlay > /dev/null
k wait --for=condition=complete job/schulkern-bootstrap --timeout=180s || die "the second bootstrap did not complete"
k logs job/schulkern-bootstrap | grep -q 'version 2 is current; the roles are in place.' || die "the second bootstrap changed something"
k logs job/schulkern-bootstrap

step "PostgreSQL accepts only the app and its jobs"
probe() { # probe <name> <labels> → the pod's phase
  k run "$1" --image="$POSTGRES_IMAGE" --restart=Never --labels="$2" --command -- pg_isready -h postgres -p 5432 -t 10 > /dev/null
  phase=""
  for _ in $(seq 1 90); do
    phase=$(k get pod "$1" -o jsonpath='{.status.phase}')
    case "$phase" in Succeeded | Failed) break ;; esac
    sleep 2
  done
  echo "$phase"
}
denied=$(probe probe-denied rehearsal/probe=true)
allowed=$(probe probe-allowed rehearsal/probe=true,schulkern/db-access=true)
echo "a pod without schulkern/db-access: $denied; with it: $allowed"
[ "$denied" = Failed ] && [ "$allowed" = Succeeded ] || die "the network policy of PostgreSQL does not hold"

step "init (one-off Job)"
cat << EOF | k apply -f - > /dev/null
apiVersion: batch/v1
kind: Job
metadata:
  name: schulkern-init
spec:
  backoffLimit: 0
  template:
    metadata:
      labels:
        schulkern/db-access: "true"
    spec:
      restartPolicy: Never
      securityContext: {runAsNonRoot: true, runAsUser: 65532}
      containers:
        - name: init
          image: $IMAGE
          args: [init, --school-name, Spiel-Schule, --admin-email, admin@demo.schulkern.test]
          env:
            - name: SCHULKERN_DB_URL
              valueFrom: {secretKeyRef: {name: schulkern, key: SCHULKERN_DB_URL}}
EOF
k wait --for=condition=complete job/schulkern-init --timeout=180s || die "init did not complete"
k logs job/schulkern-init > /tmp/init.log
cat /tmp/init.log
grep -q 'the installation is initialised' /tmp/init.log || die "init did not report the initialisation"
if grep -q -E 'admin@|demo\.schulkern\.test|Spiel-Schule' /tmp/init.log; then die "the init output shows personal data"; fi

smoke() { # smoke <phase>: the smoke test (backend/tools/rehearsalsmoke) in the toolchain image
  docker run --rm --network kind -v "$REPO_HOST:/work" -v schulkern_go_mod:/go/pkg/mod -v schulkern_cache:/cache \
    -w /work/backend -e REHEARSAL_URL="http://$NODE:30080" -e REHEARSAL_ORIGIN="$ORIGIN" \
    -e REHEARSAL_MAILPIT="http://$NODE:30025" \
    schulkern-toolchain:local go run ./tools/rehearsalsmoke "$1"
}

step "smoke K2 (sign-in, second factor) and K4 (live feedback) against the image"
smoke install || die "the smoke test failed"

step "one entry in the access log"
k exec postgres-0 -- psql -q -v ON_ERROR_STOP=1 -U postgres -d schulkern -c "SELECT audit.append(now(), NULL, 'SYSTEM', NULL, 'READ', NULL, '{access_log}', 'ACCESS_LOG', NULL, NULL)" > /dev/null

step "backup (CronJob in the PostgreSQL image, copy-self)"
k create job backup-1 --from=cronjob/schulkern-backup-nightly > /dev/null
k wait --for=condition=complete job/backup-1 --timeout=300s || { k logs job/backup-1 --all-containers || true; die "the backup failed"; }
k logs job/backup-1

step "restore test (UJ-12.S4)"
k create job restore-test-1 --from=cronjob/schulkern-restore-test > /dev/null
k wait --for=condition=complete job/restore-test-1 --timeout=600s || { k logs job/restore-test-1 --all-containers || true; die "the restore test failed"; }
k logs job/restore-test-1
mailed=""
for _ in $(seq 1 30); do
  if wget -q -O - "http://$NODE:30025/api/v1/search?query=subject%3A%22restore%20test%22" | grep -q '"Subject":"Schulkern restore test: passed"'; then
    mailed=1
    break
  fi
  sleep 2
done
[ -n "$mailed" ] || die "the restore-test result was not mailed to the operator"
echo "the operator has the mail \"Schulkern restore test: passed\""

step "full restore into a new database"
k scale deployment/schulkern --replicas=0 > /dev/null
k wait --for=delete pod -l app.kubernetes.io/component=app --timeout=120s > /dev/null 2>&1 || true
k exec postgres-0 -- psql -q -U postgres -d postgres -c 'DROP DATABASE schulkern WITH (FORCE)' -c 'CREATE DATABASE schulkern'
# The operator's restore Job: bootstrap (the roles and the owner of the new database), then the
# restore in the PostgreSQL image.
# The generated ConfigMap's name carries a content hash.
CONFIG_MAP=$(k get configmap -l app.kubernetes.io/part-of=schulkern -o name | sed 's|^configmap/||' | grep '^schulkern-config' | head -n 1)
[ -n "$CONFIG_MAP" ] || die "the ConfigMap of the installation is missing"
cat << EOF | k apply -f - > /dev/null
apiVersion: batch/v1
kind: Job
metadata:
  name: schulkern-restore
spec:
  backoffLimit: 0
  template:
    metadata:
      labels:
        schulkern/db-access: "true"
    spec:
      restartPolicy: Never
      securityContext: {runAsNonRoot: true, runAsUser: 65532, runAsGroup: 65532, fsGroup: 65532}
      initContainers:
        - name: copy-self
          image: $IMAGE
          args: [copy-self, /work/schulkern]
          volumeMounts: [{name: work, mountPath: /work}]
        - name: bootstrap
          image: $IMAGE
          args: [bootstrap]
          env:
            - name: SCHULKERN_DB_URL
              valueFrom: {secretKeyRef: {name: schulkern, key: SCHULKERN_DB_URL}}
            - name: SCHULKERN_BOOTSTRAP_DB_URL
              valueFrom: {secretKeyRef: {name: schulkern-db-admin, key: SCHULKERN_BOOTSTRAP_DB_URL}}
      containers:
        - name: restore
          image: $POSTGRES_IMAGE
          command: [/work/schulkern, restore, --by, rehearsal]
          envFrom: [{configMapRef: {name: $CONFIG_MAP}}]
          env:
            - name: HOME
              value: /tmp
            - name: SCHULKERN_DB_URL
              valueFrom: {secretKeyRef: {name: schulkern, key: SCHULKERN_DB_URL}}
            # The access log comes back as superuser: the app's role can only append.
            - name: SCHULKERN_BOOTSTRAP_DB_URL
              valueFrom: {secretKeyRef: {name: schulkern-db-admin, key: SCHULKERN_BOOTSTRAP_DB_URL}}
          volumeMounts:
            - {name: work, mountPath: /work}
            - {name: blobs, mountPath: /data/blobs}
            - {name: backups, mountPath: /data/backups, readOnly: true}
      volumes:
        - {name: work, emptyDir: {}}
        - {name: blobs, persistentVolumeClaim: {claimName: schulkern-blobs}}
        - {name: backups, persistentVolumeClaim: {claimName: schulkern-backups}}
EOF
k wait --for=condition=complete job/schulkern-restore --timeout=600s || { k logs job/schulkern-restore --all-containers || true; die "the restore failed"; }
k logs job/schulkern-restore --all-containers
k logs job/schulkern-restore -c restore | grep -q 'access log: 1 entries, chain VALID' || die "the access log did not come back"
k scale deployment/schulkern --replicas=1 > /dev/null
k rollout status deployment/schulkern --timeout=300s || die "the app did not start on the restored database"

step "smoke after the restore: the admin and her second factor are back"
smoke restored || die "the smoke test after the restore failed"

step "done"
echo "REHEARSAL OK in $(($(date +%s) - started))s"
