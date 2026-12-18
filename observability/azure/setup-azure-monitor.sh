#!/usr/bin/env bash
# Setup Azure Monitor for direct OTLP ingestion from gh-aw (no collector).
#
# Architecture:
#   gh-aw (GitHub Actions) --OTLP/HTTP--> Azure Monitor DCR endpoint
#     --> Azure Monitor Workspace (PromQL) --> Azure Managed Grafana
#
# Prerequisites:
#   - az CLI logged in with Owner/Contributor on the subscription
#   - gh CLI logged in (for setting repo variables)
#
# Usage:
#   ./setup-azure-monitor.sh                    # provision everything
#   ./setup-azure-monitor.sh --skip-grafana     # skip Managed Grafana creation
#   ./setup-azure-monitor.sh --destroy          # tear down the resource group

set -euo pipefail

# ── Configuration ───────────────────────────────────────────────────────────
SUBSCRIPTION="7be1b9e7-57ca-47ff-b5ab-82e7ccb8c611"
RESOURCE_GROUP="gh-aw-rg"
LOCATION="westus2"
REPO="eedorenko/agentic-factory-v2"

AMW_NAME="gh-aw-amw"
LAW_NAME="gh-aw-law"
DCE_NAME="gh-aw-dce"
DCR_NAME="gh-aw-dcr"
GRAFANA_NAME="gh-aw-grafana"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKIP_GRAFANA=false
DESTROY=false

for arg in "$@"; do
  case "$arg" in
    --skip-grafana) SKIP_GRAFANA=true ;;
    --destroy)      DESTROY=true ;;
    *)              echo "Unknown flag: $arg" >&2; exit 1 ;;
  esac
done

# ── Helpers ─────────────────────────────────────────────────────────────────
info()  { echo "==> $*"; }
ok()    { echo "  ✓ $*"; }
fail()  { echo "  ✗ $*" >&2; exit 1; }

az_sub() { az account set --subscription "$SUBSCRIPTION"; }

# ── Destroy ─────────────────────────────────────────────────────────────────
if $DESTROY; then
  info "Destroying resource group $RESOURCE_GROUP"
  az_sub
  az group delete --name "$RESOURCE_GROUP" --yes --no-wait
  ok "Deletion initiated (async)"
  exit 0
fi

# ── Step 1: Resource Group ──────────────────────────────────────────────────
info "Creating resource group: $RESOURCE_GROUP"
az_sub
az group create \
  --name "$RESOURCE_GROUP" \
  --location "$LOCATION" \
  --output none
ok "$RESOURCE_GROUP"

# ── Step 2: Log Analytics Workspace ────────────────────────────────────────
# Required by the DCR even though Phase 1 only uses metrics.
info "Creating Log Analytics Workspace: $LAW_NAME"
az monitor log-analytics workspace create \
  --workspace-name "$LAW_NAME" \
  --resource-group "$RESOURCE_GROUP" \
  --location "$LOCATION" \
  --output none
LAW_ID=$(az monitor log-analytics workspace show \
  --workspace-name "$LAW_NAME" \
  --resource-group "$RESOURCE_GROUP" \
  --query id --output tsv)
ok "$LAW_NAME ($LAW_ID)"

# ── Step 3: Azure Monitor Workspace (Prometheus store) ─────────────────────
info "Creating Azure Monitor Workspace: $AMW_NAME"
az monitor account create \
  --name "$AMW_NAME" \
  --resource-group "$RESOURCE_GROUP" \
  --location "$LOCATION" \
  --output none
AMW_ID=$(az monitor account show \
  --name "$AMW_NAME" \
  --resource-group "$RESOURCE_GROUP" \
  --query id --output tsv)
ok "$AMW_NAME ($AMW_ID)"

# ── Step 4: Data Collection Endpoint ───────────────────────────────────────
info "Creating Data Collection Endpoint: $DCE_NAME"
az monitor data-collection endpoint create \
  --name "$DCE_NAME" \
  --resource-group "$RESOURCE_GROUP" \
  --location "$LOCATION" \
  --public-network-access Enabled \
  --output none
DCE_ID=$(az monitor data-collection endpoint show \
  --name "$DCE_NAME" \
  --resource-group "$RESOURCE_GROUP" \
  --query id --output tsv)
ok "$DCE_NAME ($DCE_ID)"

# ── Step 5: Data Collection Rule (ARM template) ───────────────────────────
info "Deploying Data Collection Rule: $DCR_NAME"
DEPLOY_OUTPUT=$(az deployment group create \
  --resource-group "$RESOURCE_GROUP" \
  --template-file "$SCRIPT_DIR/dcr-otlp.json" \
  --parameters \
    dataCollectionRuleName="$DCR_NAME" \
    location="$LOCATION" \
    dataCollectionEndpointId="$DCE_ID" \
    azureMonitorWorkspaceResourceId="$AMW_ID" \
    logAnalyticsWorkspaceResourceId="$LAW_ID" \
  --query 'properties.outputs' \
  --output json)

DCR_ID=$(echo "$DEPLOY_OUTPUT" | jq -r '.dataCollectionRuleId.value')
DCR_IMMUTABLE_ID=$(echo "$DEPLOY_OUTPUT" | jq -r '.dataCollectionRuleImmutableId.value')
ok "$DCR_NAME (immutableId: $DCR_IMMUTABLE_ID)"

# ── Step 6: Enable Ingestion ID on DCR ────────────────────────────────────
# The Ingestion ID allows unauthenticated OTLP ingestion — no Entra ID needed.
# Requires api-version 2025-05-11 or later.
info "Enabling Ingestion ID on DCR"
DCR_BODY=$(az rest --method GET \
  --url "https://management.azure.com${DCR_ID}?api-version=2025-05-11")

# Add enableUnauthenticatedIngestion + ingestionIds to the DCR properties.
# GitHub Actions runners are server-side, so no allowedOrigins CORS restriction needed.
DCR_UPDATED=$(echo "$DCR_BODY" | jq '
  .properties.enableUnauthenticatedIngestion = true |
  .properties.unauthenticatedIngestion = {
    "ingestionIds": [
      {
        "name": "gh-aw-otlp"
      }
    ]
  }')

az rest --method PUT \
  --url "https://management.azure.com${DCR_ID}?api-version=2025-05-11" \
  --body "$DCR_UPDATED" \
  --output none

# Retrieve the generated Ingestion ID value
INGESTION_ID=$(az rest --method GET \
  --url "https://management.azure.com${DCR_ID}?api-version=2025-05-11" \
  | jq -r '.properties.unauthenticatedIngestion.ingestionIds[0].ingestionId // empty')

if [[ -z "$INGESTION_ID" ]]; then
  info "Warning: Could not extract Ingestion ID token. Dumping unauthenticatedIngestion:"
  az rest --method GET \
    --url "https://management.azure.com${DCR_ID}?api-version=2025-05-11" \
    | jq '.properties.unauthenticatedIngestion'
  fail "Ingestion ID not found after enabling. Check DCR properties above."
fi
ok "Ingestion ID: $INGESTION_ID"

# ── Step 7: Azure Managed Grafana ──────────────────────────────────────────
if $SKIP_GRAFANA; then
  info "Skipping Managed Grafana (--skip-grafana)"
else
  info "Creating Azure Managed Grafana: $GRAFANA_NAME"
  az grafana create \
    --name "$GRAFANA_NAME" \
    --resource-group "$RESOURCE_GROUP" \
    --sku Standard \
    --output none

  GRAFANA_URL=$(az grafana show \
    --name "$GRAFANA_NAME" \
    --resource-group "$RESOURCE_GROUP" \
    --query properties.endpoint --output tsv)
  ok "$GRAFANA_NAME ($GRAFANA_URL)"

  # Grant Grafana "Monitoring Data Reader" on the Azure Monitor Workspace
  info "Granting Grafana access to Azure Monitor Workspace"
  GRAFANA_PRINCIPAL=$(az grafana show \
    --name "$GRAFANA_NAME" \
    --resource-group "$RESOURCE_GROUP" \
    --query identity.principalId --output tsv)

  az role assignment create \
    --assignee "$GRAFANA_PRINCIPAL" \
    --role "Monitoring Data Reader" \
    --scope "$AMW_ID" \
    --output none
  ok "Monitoring Data Reader → $GRAFANA_NAME"
fi

# ── Step 8: Build metrics endpoint URL ─────────────────────────────────────
# Format: https://<metrics-dce>.<region>.metrics.ingest.monitor.azure.com
#         /dataCollectionRules/<immutable-id>/streams/Custom-Metrics-Otel/otlp/v1/metrics
info "Building OTLP metrics endpoint"
METRICS_DCE=$(az monitor data-collection endpoint show \
  --name "$DCE_NAME" \
  --resource-group "$RESOURCE_GROUP" \
  --query 'metricsIngestion.endpoint' --output tsv)

METRICS_ENDPOINT="${METRICS_DCE}/dataCollectionRules/${DCR_IMMUTABLE_ID}/streams/Custom-Metrics-Otel/otlp/v1/metrics"
ok "Endpoint: $METRICS_ENDPOINT"

# ── Step 9: Set repo variables ─────────────────────────────────────────────
info "Setting GitHub repo variables on $REPO"

gh variable set OTEL_EXPORTER_OTLP_METRICS_ENDPOINT \
  --repo "$REPO" \
  --body "$METRICS_ENDPOINT"
ok "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"

gh variable set GH_AW_AZURE_MONITOR_OTLP_ENDPOINT \
  --repo "$REPO" \
  --body "$METRICS_ENDPOINT"
ok "GH_AW_AZURE_MONITOR_OTLP_ENDPOINT"

gh variable set OTEL_EXPORTER_OTLP_METRICS_PROTOCOL \
  --repo "$REPO" \
  --body "http/protobuf"
ok "OTEL_EXPORTER_OTLP_METRICS_PROTOCOL"

# ── Summary ─────────────────────────────────────────────────────────────────
echo ""
echo "════════════════════════════════════════════════════════════════"
echo "  Azure Monitor OTLP setup complete"
echo "════════════════════════════════════════════════════════════════"
echo "  Resource Group:     $RESOURCE_GROUP"
echo "  AMW:                $AMW_NAME"
echo "  DCR Immutable ID:   $DCR_IMMUTABLE_ID"
echo "  Ingestion ID:       $INGESTION_ID"
echo "  Metrics Endpoint:   $METRICS_ENDPOINT"
if ! $SKIP_GRAFANA; then
echo "  Grafana URL:        $GRAFANA_URL"
fi
echo ""
echo "  Repo variables set on: $REPO"
echo "    OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"
echo "    OTEL_EXPORTER_OTLP_METRICS_PROTOCOL=http/protobuf"
echo ""
echo "  No OTEL_EXPORTER_OTLP_HEADERS needed (Ingestion ID auth)."
echo ""
echo "  Next steps:"
echo "    1. Trigger a workflow run to generate metrics"
echo "    2. Query AMW: gh_aw_job_duration_seconds_count"
echo "    3. Import dashboards to Managed Grafana"
echo "════════════════════════════════════════════════════════════════"
