# Azure Monitor OTLP integration

gh-aw workflows export OpenTelemetry metrics directly to Azure Monitor over
OTLP/HTTP. No collector is involved.

## Architecture

```text
 GitHub Actions (gh-aw workflow run)
   │  OTLP/HTTP (http/protobuf), metrics only
   ▼
 Azure Monitor Data Collection Endpoint (DCE)   <metrics-dce>.<region>.metrics.ingest.monitor.azure.com
   │  .../dataCollectionRules/<immutable-id>/streams/Custom-Metrics-Otel/otlp/v1/metrics
   ▼
 Data Collection Rule (gh-aw-dcr, dcr-otlp.json)
   │
   ├──► Azure Monitor Workspace (gh-aw-amw)  ── PromQL ──► Azure Managed Grafana (gh-aw-grafana)
   └──► Log Analytics Workspace (gh-aw-law)
```

| Resource | Name | Purpose |
| --- | --- | --- |
| Resource group | `gh-aw-rg` | Holds everything below |
| Data Collection Endpoint | `gh-aw-dce` | OTLP metrics ingestion URL |
| Data Collection Rule | `gh-aw-dcr` | Routes the `Custom-Metrics-Otel` stream to the workspaces |
| Azure Monitor Workspace | `gh-aw-amw` | Prometheus-compatible metric store (PromQL) |
| Log Analytics Workspace | `gh-aw-law` | Secondary destination |
| Managed Grafana | `gh-aw-grafana` | Dashboards; reads AMW with the `Monitoring Data Reader` role |

Ingestion is authenticated with the DCR Ingestion ID, so no Entra ID token and
no `OTEL_EXPORTER_OTLP_HEADERS` are needed (the optional `Authorization` header
in the workflow snippet below can be left unset).

> **Security note:** The Ingestion ID is an ingestion credential, and
> `setup-azure-monitor.sh` prints it to stdout. Avoid running the script in
> shared or logged terminals/CI, and treat any captured output as sensitive.

## Setup

Prerequisites: `az` logged in (Owner/Contributor on the subscription) and `gh`
logged in with permission to set repo variables.

```bash
cd observability/azure
./setup-azure-monitor.sh                 # provision everything
./setup-azure-monitor.sh --skip-grafana  # skip Managed Grafana
./setup-azure-monitor.sh --destroy       # delete the resource group
```

The script ([`setup-azure-monitor.sh`](setup-azure-monitor.sh)):

1. Creates the resource group, Log Analytics workspace, Azure Monitor
   workspace and DCE.
2. Deploys the DCR from the ARM template [`dcr-otlp.json`](dcr-otlp.json) and
   enables the Ingestion ID.
3. Creates Managed Grafana and grants it `Monitoring Data Reader` on the AMW.
4. Builds the metrics endpoint URL and sets the repo variables
   `GH_AW_AZURE_MONITOR_OTLP_ENDPOINT` (read by the workflows),
   `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` (same URL) and
   `OTEL_EXPORTER_OTLP_METRICS_PROTOCOL=http/protobuf`.

### Workflow configuration

The Executor workflow (`.github/workflows/executor.md`) configures export
through the `observability.otlp` frontmatter:

```yaml
observability:
  otlp:
    endpoint: ${{ vars.GH_AW_AZURE_MONITOR_OTLP_ENDPOINT }}
    headers:
      Authorization: ${{ secrets.GH_AW_AZURE_MONITOR_OTLP_AUTH }}
```

The setup script sets the repo variable `GH_AW_AZURE_MONITOR_OTLP_ENDPOINT` to
the metrics endpoint it prints, so no manual step is needed. The
`Authorization` header comes from the optional secret
`GH_AW_AZURE_MONITOR_OTLP_AUTH`. It is not needed for the Ingestion ID
endpoint, and a missing secret is harmless.

## Verify metrics are flowing

1. Trigger any gh-aw workflow run (for example, comment `@executor` on an
   issue) and wait for it to finish.
2. Check that the run did not log OTLP export errors. A missing or empty
   endpoint is ignored gracefully and the run still succeeds.
3. In the Azure portal, open **gh-aw-amw → Metrics** (or Managed Grafana →
   **Explore**, with the AMW as the Prometheus data source) and run:

   ```promql
   gh_aw_job_duration_seconds_count
   ```

   A non-empty result confirms ingestion. Metrics typically appear within a
   few minutes of the run finishing.
4. Narrow by workflow or job with label matchers, for example
   `gh_aw_job_duration_seconds_count{job="agent"}`. Label names depend on the
   gh-aw version, so inspect the returned series first.

Troubleshooting:

- **No data**: confirm the endpoint variable is set and ends with
  `/streams/Custom-Metrics-Otel/otlp/v1/metrics`, and that the protocol is
  `http/protobuf`.
- **HTTP 401/403 on export**: the Ingestion ID was not enabled on the DCR;
  re-run the setup script.
- **Grafana shows no data**: confirm the Grafana managed identity has
  `Monitoring Data Reader` on `gh-aw-amw`.
