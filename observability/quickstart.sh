#!/usr/bin/env bash
# One-command quickstart for the gh-aw -> OpenTelemetry Collector -> Prometheus -> Grafana stack.
# Automates docs/guides/visualizing-gh-aw-metrics-prometheus-grafana.md on a local, disposable
# k3d (preferred) or kind cluster.
#
#   observability/quickstart.sh            create or update everything
#   observability/quickstart.sh --destroy  tear everything down
#   observability/quickstart.sh --help
#
# Needs observability/grafana/ (dashboards and the synthetic seeder) next to this script. That
# toolkit lives on the #608 branch until it merges. Bash 3.2 compatible (macOS and Linux).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
COLLECTOR_MANIFEST="$SCRIPT_DIR/collector/otel-collector.yaml"
GRAFANA_DIR="$SCRIPT_DIR/grafana"
SEEDER_FILE="$GRAFANA_DIR/tools/seed-metrics.mjs"

CLUSTER="gh-aw-quickstart"
NAMESPACE="monitoring"
RELEASE="kube-prometheus-stack" # must match the ServiceMonitor `release:` label in the collector manifest
GRAFANA_PORT=3000
OTLP_PORT=4318
DO_DESTROY=0
DO_SEED=1
DO_NGROK=1
STATE_BASE="${GH_AW_QUICKSTART_STATE:-$HOME/.gh-aw-quickstart}"

usage() {
  cat <<EOF
Usage: observability/quickstart.sh [options]

Creates (or reuses) a local Kubernetes cluster, installs kube-prometheus-stack, deploys the
OpenTelemetry Collector, imports the 7 gh-aw SLO dashboards, starts a synthetic metrics seeder
and exposes the collector's OTLP endpoint through an ngrok tunnel. Safe to re-run.

Options:
  --destroy              Delete the cluster (see --cluster), stop its port-forwards and ngrok, remove its local state
  --cluster NAME         Cluster name (default: $CLUSTER)
  --grafana-port PORT    Local port for Grafana (default: $GRAFANA_PORT)
  --otlp-port PORT       Local port for the collector's OTLP/HTTP receiver (default: $OTLP_PORT)
  --no-seed              Do not run the synthetic seeder (remove it if present)
  --no-ngrok             Do not start an ngrok tunnel
  -h, --help             Show this help

Required tools: docker (running), kubectl, helm, jq, curl, k3d or kind, and ngrok (unless --no-ngrok).
EOF
}

# ---------- output helpers ----------
STEP=0
step() { STEP=$((STEP + 1)); printf '\n==> [%s] %s\n' "$STEP" "$*"; }
info() { printf '    %s\n' "$*"; }
ok() { printf '    OK: %s\n' "$*"; }
warn() { printf '    WARN: %s\n' "$*" >&2; }
die() { printf '\nERROR: %s\n' "$*" >&2; exit 1; }

have() { command -v "$1" >/dev/null 2>&1; }

# ---------- argument parsing ----------
while [ $# -gt 0 ]; do
  case "$1" in
    --destroy) DO_DESTROY=1 ;;
    --no-seed) DO_SEED=0 ;;
    --no-ngrok) DO_NGROK=0 ;;
    --cluster) [ $# -ge 2 ] || die "--cluster needs a value"; CLUSTER="$2"; shift ;;
    --grafana-port) [ $# -ge 2 ] || die "--grafana-port needs a value"; GRAFANA_PORT="$2"; shift ;;
    --otlp-port) [ $# -ge 2 ] || die "--otlp-port needs a value"; OTLP_PORT="$2"; shift ;;
    -h | --help) usage; exit 0 ;;
    *) usage >&2; die "unknown option: $1" ;;
  esac
  shift
done

case "$GRAFANA_PORT$OTLP_PORT" in
  *[!0-9]*) die "ports must be numbers" ;;
esac
case "$CLUSTER" in
  *[!a-z0-9-]* | "") die "cluster name must be lowercase letters, digits and hyphens" ;;
esac

# ---------- state (pid files, logs, generated credentials), kept per cluster ----------
STATE_DIR="$STATE_BASE/$CLUSTER"
mkdir -p "$STATE_DIR"
chmod 700 "$STATE_BASE" "$STATE_DIR"

pid_alive() { [ -f "$STATE_DIR/$1.pid" ] && kill -0 "$(cat "$STATE_DIR/$1.pid")" 2>/dev/null; }

stop_bg() {
  if pid_alive "$1"; then
    kill "$(cat "$STATE_DIR/$1.pid")" 2>/dev/null || true
    info "stopped $1"
  fi
  rm -f "$STATE_DIR/$1.pid" "$STATE_DIR/$1.cmd"
}

# Reuse a live process only if it was started with the same command line (same cluster context
# and ports); otherwise replace it so a changed --cluster or port never keeps a stale forward.
start_bg() {
  local name="$1"
  shift
  if pid_alive "$name"; then
    if [ "$(cat "$STATE_DIR/$name.cmd" 2>/dev/null)" = "$*" ]; then
      info "$name already running (pid $(cat "$STATE_DIR/$name.pid"))"
      return 0
    fi
    info "$name was started with different settings, restarting it"
    stop_bg "$name"
  fi
  printf '%s' "$*" >"$STATE_DIR/$name.cmd"
  nohup "$@" >"$STATE_DIR/$name.log" 2>&1 &
  echo $! >"$STATE_DIR/$name.pid"
  disown 2>/dev/null || true
}

port_in_use() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

require_free_port() { # name port label
  if ! pid_alive "$1" && port_in_use "$2"; then
    die "local port $2 (needed for $3) is already in use. Free it or pick another port."
  fi
}

wait_for() { # description attempts command...
  local what="$1" tries="$2" i=0
  shift 2
  until "$@" >/dev/null 2>&1; do
    i=$((i + 1))
    [ "$i" -ge "$tries" ] && return 1
    sleep 2
  done
  info "$what ready"
}

# ---------- cluster discovery ----------
RUNTIME=""
CTX=""

cluster_in_k3d() {
  local names
  have k3d || return 1
  names="$(k3d cluster list --no-headers 2>/dev/null | awk '{print $1}')" || return 1
  printf '%s\n' "$names" | grep -qx "$CLUSTER"
}
cluster_in_kind() {
  local names
  have kind || return 1
  names="$(kind get clusters 2>/dev/null)" || return 1
  printf '%s\n' "$names" | grep -qx "$CLUSTER"
}

kc() { kubectl --context "$CTX" "$@"; }
hm() { helm --kube-context "$CTX" "$@"; }

# ---------- destroy ----------
if [ "$DO_DESTROY" = 1 ]; then
  step "Stopping background processes"
  stop_bg ngrok
  stop_bg grafana-pf
  stop_bg otlp-pf
  step "Deleting cluster '$CLUSTER'"
  found=0
  if cluster_in_k3d; then
    k3d cluster delete "$CLUSTER" && found=1
  fi
  if cluster_in_kind; then
    kind delete cluster --name "$CLUSTER" && found=1
  fi
  if [ "$found" = 1 ]; then ok "cluster deleted"; else info "no cluster named '$CLUSTER' found (nothing to delete)"; fi
  step "Removing local state for cluster '$CLUSTER'"
  rm -rf "$STATE_DIR"
  rmdir "$STATE_BASE" 2>/dev/null || true
  ok "done"
  exit 0
fi

# ---------- preflight ----------
step "Checking required tools and files"
missing=""
need() { have "$1" || missing="$missing\n  - $1: $2"; }
need docker "https://docs.docker.com/get-docker/"
need kubectl "https://kubernetes.io/docs/tasks/tools/ (macOS: brew install kubectl)"
need helm "https://helm.sh/docs/intro/install/ (macOS: brew install helm)"
need jq "https://jqlang.github.io/jq/download/ (macOS: brew install jq)"
need curl "install with your package manager"
if ! have k3d && ! have kind; then
  missing="$missing\n  - k3d (preferred) or kind: https://k3d.io (macOS: brew install k3d) or https://kind.sigs.k8s.io"
fi
if [ "$DO_NGROK" = 1 ]; then
  need ngrok "https://ngrok.com/download, then run: ngrok config add-authtoken <token> (or pass --no-ngrok)"
fi
if [ -n "$missing" ]; then
  printf 'Missing required tools:%b\n' "$missing" >&2
  die "install the tools above and re-run"
fi
docker info >/dev/null 2>&1 || die "docker is installed but the daemon is not running or not reachable"

[ -f "$COLLECTOR_MANIFEST" ] || die "missing $COLLECTOR_MANIFEST"
if [ ! -d "$GRAFANA_DIR/dashboards" ] || { [ "$DO_SEED" = 1 ] && [ ! -f "$SEEDER_FILE" ]; }; then
  die "dashboards and seeder not found under $GRAFANA_DIR. That toolkit lives on the #608 branch (executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics) until it merges; check it out together with this script."
fi
ok "all tools and files present"

# ---------- 1. cluster ----------
step "Detecting or creating a Kubernetes cluster ('$CLUSTER')"
if cluster_in_k3d; then
  RUNTIME=k3d
  info "found existing k3d cluster, reusing it"
  k3d cluster start "$CLUSTER" >/dev/null 2>&1 || true
elif cluster_in_kind; then
  RUNTIME=kind
  info "found existing kind cluster, reusing it"
elif have k3d; then
  RUNTIME=k3d
  info "creating k3d cluster"
  k3d cluster create "$CLUSTER" --wait
else
  RUNTIME=kind
  info "k3d not installed, creating kind cluster"
  kind create cluster --name "$CLUSTER" --wait 180s
fi
CTX="$RUNTIME-$CLUSTER"
if ! kubectl config get-contexts -o name | grep -x "$CTX" >/dev/null; then
  if [ "$RUNTIME" = k3d ]; then
    k3d kubeconfig merge "$CLUSTER" --kubeconfig-merge-default >/dev/null
  else
    kind export kubeconfig --name "$CLUSTER" >/dev/null
  fi
fi
kc wait --for=condition=Ready nodes --all --timeout=180s >/dev/null
ok "using $RUNTIME cluster, kubectl context '$CTX'"

# ---------- 2. kube-prometheus-stack ----------
step "Installing kube-prometheus-stack (Helm release '$RELEASE')"
hm repo add prometheus-community https://prometheus-community.github.io/helm-charts --force-update >/dev/null
hm repo update prometheus-community >/dev/null
hm upgrade --install "$RELEASE" prometheus-community/kube-prometheus-stack \
  --namespace "$NAMESPACE" --create-namespace \
  --set alertmanager.enabled=false \
  --set prometheus.prometheusSpec.retention=30d \
  --set 'prometheus.prometheusSpec.storageSpec.volumeClaimTemplate.spec.accessModes[0]=ReadWriteOnce' \
  --set prometheus.prometheusSpec.storageSpec.volumeClaimTemplate.spec.resources.requests.storage=10Gi \
  --wait --timeout 10m >/dev/null
ok "kube-prometheus-stack installed in namespace '$NAMESPACE'"

# ---------- 3. OTEL collector ----------
step "Deploying the OpenTelemetry Collector (delta_to_cumulative, metric_expiration, ServiceMonitor)"
APPLY_OUT="$(kc apply -f "$COLLECTOR_MANIFEST")"
# Mounted ConfigMap changes are not picked up by the running pod. Restart only when the config
# changed: a restart clears the delta_to_cumulative state (counter reset) and pauses OTLP ingest.
if printf '%s\n' "$APPLY_OUT" | grep -q '^configmap/otel-collector-config configured'; then
  kc -n "$NAMESPACE" rollout restart deploy/otel-collector >/dev/null
fi
kc -n "$NAMESPACE" rollout status deploy/otel-collector --timeout=180s >/dev/null
ok "collector running; Prometheus scrapes it through the ServiceMonitor"

# ---------- 4. synthetic seeder ----------
if [ "$DO_SEED" = 1 ]; then
  step "Starting the synthetic metrics seeder"
  kc -n "$NAMESPACE" create configmap gh-aw-seeder --from-file=seed-metrics.mjs="$SEEDER_FILE" \
    --dry-run=client -o yaml | kc apply -f - >/dev/null
  SEED_SUM="$(cksum <"$SEEDER_FILE" | awk '{print $1}')" # restarts the pod when the script changes
  kc apply -f - >/dev/null <<EOF
apiVersion: apps/v1
kind: Deployment
metadata:
  name: gh-aw-seeder
  namespace: $NAMESPACE
  labels: { app: gh-aw-seeder }
spec:
  replicas: 1
  selector:
    matchLabels: { app: gh-aw-seeder }
  template:
    metadata:
      labels: { app: gh-aw-seeder }
      annotations: { seeder-checksum: "$SEED_SUM" }
    spec:
      containers:
        - name: seeder
          image: node:22-alpine
          command: ["node", "/app/seed-metrics.mjs", "--port", "9101"]
          ports: [{ name: metrics, containerPort: 9101 }]
          volumeMounts: [{ name: code, mountPath: /app }]
      volumes:
        - name: code
          configMap: { name: gh-aw-seeder }
---
apiVersion: v1
kind: Service
metadata:
  name: gh-aw-seeder
  namespace: $NAMESPACE
  labels: { app: gh-aw-seeder }
spec:
  selector: { app: gh-aw-seeder }
  ports: [{ name: metrics, port: 9101, targetPort: metrics }]
---
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: gh-aw-seeder
  namespace: $NAMESPACE
  labels: { release: $RELEASE, app: gh-aw-seeder }
spec:
  selector:
    matchLabels: { app: gh-aw-seeder }
  endpoints:
    - { port: metrics, path: /metrics, interval: 15s }
EOF
  kc -n "$NAMESPACE" rollout status deploy/gh-aw-seeder --timeout=180s >/dev/null
  ok "seeder running (SYNTHETIC data; it mixes with real telemetry, use --no-seed to remove it)"
else
  step "Skipping the synthetic seeder (--no-seed)"
  kc -n "$NAMESPACE" delete deploy,svc,configmap,servicemonitor -l app=gh-aw-seeder --ignore-not-found >/dev/null 2>&1 || true
  kc -n "$NAMESPACE" delete configmap gh-aw-seeder --ignore-not-found >/dev/null 2>&1 || true
  ok "seeder not deployed"
fi

# ---------- 5. Grafana access and dashboards ----------
step "Importing the SLO dashboards into Grafana"
GRAFANA_URL="http://localhost:$GRAFANA_PORT"
require_free_port grafana-pf "$GRAFANA_PORT" "Grafana"
start_bg grafana-pf kubectl --context "$CTX" -n "$NAMESPACE" port-forward "svc/$RELEASE-grafana" "$GRAFANA_PORT:80"
wait_for "Grafana" 30 curl -fsS "$GRAFANA_URL/api/health" ||
  die "Grafana did not become reachable on $GRAFANA_URL. See $STATE_DIR/grafana-pf.log"

GRAFANA_PASSWORD="$(kc -n "$NAMESPACE" get secret "$RELEASE-grafana" -o jsonpath='{.data.admin-password}' | base64 --decode)"
gcurl() { curl -fsS -u "admin:$GRAFANA_PASSWORD" -H 'Content-Type: application/json' "$@"; }

DS_UID="$(gcurl "$GRAFANA_URL/api/datasources" | jq -r '[.[] | select(.type == "prometheus")][0].uid // empty')"
[ -n "$DS_UID" ] || die "no Prometheus data source found in Grafana"
count=0
for f in "$GRAFANA_DIR"/dashboards/*.json; do
  # Point the $ds variable at the cluster's Prometheus; the fixed uids keep re-imports idempotent.
  jq --arg uid "$DS_UID" '(.templating.list[]? | select(.name == "ds") | .current) = {text: $uid, value: $uid}
    | {dashboard: ., overwrite: true, message: "gh-aw quickstart import"}' "$f" |
    gcurl -X POST "$GRAFANA_URL/api/dashboards/db" --data-binary @- >/dev/null
  count=$((count + 1))
done
ok "imported $count dashboards (data source uid '$DS_UID')"

# ---------- 6. ngrok tunnel for the OTLP endpoint ----------
OTLP_URL=""
OTLP_AUTH=""
if [ "$DO_NGROK" = 1 ]; then
  step "Exposing the collector's OTLP/HTTP receiver through ngrok"
  require_free_port otlp-pf "$OTLP_PORT" "the collector OTLP/HTTP port-forward"
  start_bg otlp-pf kubectl --context "$CTX" -n "$NAMESPACE" port-forward svc/otel-collector "$OTLP_PORT:4318"
  wait_for "collector port-forward" 15 port_in_use "$OTLP_PORT" || die "port-forward failed. See $STATE_DIR/otlp-pf.log"

  # The collector has no authentication of its own, so the tunnel enforces basic auth.
  CRED_FILE="$STATE_DIR/ngrok-credentials"
  if [ ! -f "$CRED_FILE" ]; then
    (umask 077 && printf 'gh-aw:%s' "$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')" >"$CRED_FILE")
  fi
  OTLP_AUTH="Basic $(base64 <"$CRED_FILE" | tr -d '\n')"

  start_bg ngrok ngrok http "$OTLP_PORT" --basic-auth "$(cat "$CRED_FILE")" --log=stdout
  tunnel_url() {
    curl -fsS http://127.0.0.1:4040/api/tunnels 2>/dev/null |
      jq -er --arg p ":$OTLP_PORT" '[.tunnels[] | select(.config.addr | endswith($p)) | .public_url | select(startswith("https://"))][0]'
  }
  i=0
  until OTLP_URL="$(tunnel_url)"; do
    i=$((i + 1))
    if [ "$i" -ge 20 ]; then
      tail -n 15 "$STATE_DIR/ngrok.log" >&2 || true
      die "ngrok did not report a tunnel. Check that an authtoken is configured (ngrok config add-authtoken <token>). Log: $STATE_DIR/ngrok.log"
    fi
    sleep 2
  done
  code="$(curl -s -o /dev/null -w '%{http_code}' -X POST "$OTLP_URL/v1/metrics" -H 'Content-Type: application/json' \
    -H "Authorization: $OTLP_AUTH" -d '{"resourceMetrics":[]}' || true)"
  if [ "$code" = 200 ]; then
    ok "tunnel $OTLP_URL reaches the collector (empty OTLP export returned HTTP 200)"
  else
    warn "tunnel is up at $OTLP_URL but a test OTLP export returned HTTP '$code'"
  fi
else
  step "Skipping the ngrok tunnel (--no-ngrok)"
fi

# ---------- summary ----------
OTLP_HOST="${OTLP_URL#https://}"
printf '\n==> Summary\n\n'
printf '  Cluster     %s (%s, context %s)\n' "$CLUSTER" "$RUNTIME" "$CTX"
printf '  Grafana     %s  (user: admin, password: %s)\n' "$GRAFANA_URL" "$GRAFANA_PASSWORD"
printf '  Dashboards  %s/d/gh-aw-slo-overview  (start here: glance -> scan -> commit)\n' "$GRAFANA_URL"
if [ "$DO_SEED" = 1 ]; then
  printf '  Seeder      running; dashboards show SYNTHETIC data within a few minutes\n'
fi
if [ "$DO_NGROK" = 1 ]; then
  cat <<EOF
  OTLP        $OTLP_URL  (protected by basic auth)

Next steps: send real telemetry from a gh-aw workflow

  1. Store these as repository secrets:
       GH_AW_OTEL_ENDPOINT       = $OTLP_URL
       GH_AW_OTEL_AUTHORIZATION  = $OTLP_AUTH
  2. Add this to the workflow frontmatter:

       network:
         allowed:
           - "$OTLP_HOST"
       observability:
         otlp:
           endpoint:
             - url: \${{ secrets.GH_AW_OTEL_ENDPOINT }}
               headers:
                 Authorization: \${{ secrets.GH_AW_OTEL_AUTHORIZATION }}

  3. Run the workflow, wait for the job to finish, and watch the dashboards.

  The ngrok URL changes whenever the tunnel restarts; re-run this script to restore a tunnel
  or port-forward that died (it is idempotent) and update the secret if the URL changed.
EOF
else
  printf '  OTLP        not exposed (--no-ngrok). In-cluster: otel-collector.%s.svc:4318\n' "$NAMESPACE"
fi
printf '\nTear everything down with: observability/quickstart.sh --destroy\n'
