---
title: Visualize gh-aw metrics with Prometheus and Grafana
description: End-to-end guide from observability.otlp to working SLO dashboards, using an OpenTelemetry Collector, Prometheus and Grafana on Kubernetes.
---

The [OpenTelemetry reference](/gh-aw/reference/open-telemetry/) shows how to point a workflow at an OTLP endpoint. This guide covers what comes next: run a collector, get gh-aw metrics into Prometheus, import dashboards, and know what "healthy" looks like.

## Architecture

```mermaid
flowchart LR
    subgraph GH["GitHub Actions runners"]
        W["gh-aw workflows<br/>(OTLP metrics, delta temporality)"]
    end
    subgraph K8S["Kubernetes cluster"]
        C["OTEL Collector<br/>otlp receiver → delta_to_cumulative → prometheus exporter"]
        SM["ServiceMonitor"]
        P["Prometheus"]
        G["Grafana<br/>7 SLO dashboards"]
    end
    W -- "OTLP/HTTP :4318<br/>OTLP gRPC :4317 (also accepted)" --> C
    SM -. "tells Prometheus where to scrape" .-> P
    P -- "scrape :8889 /metrics" --> C
    G -- "PromQL queries (Prometheus :9090)" --> P
    U(("You")) -- "browser :3000" --> G
```

1. gh-aw workflows emit OTLP metrics at the end of each job. gh-aw posts OTLP/HTTP to `<endpoint>/v1/metrics` (port 4318); the collector also accepts OTLP gRPC on 4317.
2. The OpenTelemetry Collector runs the `delta_to_cumulative` processor (gh-aw emits delta temporality) and exposes a Prometheus exporter on port 8889.
3. The ServiceMonitor tells Prometheus to scrape the exporter's `/metrics` endpoint.
4. Prometheus scrapes the exporter every 30s.
5. Grafana queries Prometheus (Grafana serves on container port 3000; the quickstart forwards it to `localhost:3000`) and renders the seven SLO dashboards.

> **Fast path.** `observability/quickstart.sh` automates sections 2 and 4 (and exposes the collector for section 3's first test export) on a local k3d or kind cluster. See [Quickstart script](#quickstart-script) below, or follow the manual steps to understand each piece.

> **Validation status.** The metric names, labels and temporality below are checked against the gh-aw sources in this repository (`actions/setup/js/otlp_metrics.cjs`, `specs/otel-observability-spec.md`, the OpenTelemetry reference) and against the dashboard toolkit's unit tests. The collector manifest and the steps in sections 2 and 3 have **not** been run end to end on a clean cluster by the author of this guide. Treat that as an open review item (see [Open items](#open-items)).

## Quickstart script

`observability/quickstart.sh` runs the whole guide on a local, disposable cluster with one command. It needs `docker` (running), `kubectl`, `helm`, `jq`, `curl`, `k3d` or `kind`, and `ngrok` (unless you pass `--no-ngrok`), and it checks that these binaries are installed up front. ngrok also needs an authtoken (`ngrok config add-authtoken <token>`), which the script does not check up front: a missing token surfaces when the tunnel fails to start. It also needs the dashboard toolkit in `contrib/gh-aw/observability/grafana/` (see section 4), so run it from a full checkout of this repository.

```bash
observability/quickstart.sh            # create or update everything
observability/quickstart.sh --destroy  # delete the cluster, stop ngrok and port-forwards
```

It is idempotent: re-running reuses the existing cluster, upgrades the Helm release, re-applies manifests (the collector restarts only when its ConfigMap changed) and restarts only the background processes that died. Local state (pid files, logs, ngrok credentials) is kept per cluster in `~/.gh-aw-quickstart/<cluster>`, so `--cluster` and `--destroy` never touch another cluster's port-forwards or tunnel. Two clusters cannot share the default local ports; pass `--grafana-port` and `--otlp-port` for the second one. Steps:

1. Reuse a k3d or kind cluster named `gh-aw-quickstart`, or create one (k3d preferred).
2. Install kube-prometheus-stack with Helm (release `kube-prometheus-stack`, namespace `monitoring`, Alertmanager off, Prometheus retention 30d so the 28-day baseline in C1 can fill).
3. Apply `observability/collector/otel-collector.yaml` (section 2).
4. Start the synthetic seeder as a Deployment with its own ServiceMonitor, so dashboards show data immediately (skip with `--no-seed`).
5. Port-forward Grafana to `localhost:3000` and import the seven dashboards through the Grafana API (section 4).
6. Port-forward the collector's OTLP/HTTP port and open an ngrok tunnel to it, protected with generated basic-auth credentials (skip with `--no-ngrok`).
7. Print the Grafana URL and login, and the `GH_AW_OTEL_ENDPOINT` / `GH_AW_OTEL_AUTHORIZATION` values plus the `observability.otlp` frontmatter to use.

The quickstart cluster is for evaluation only. The seeder's synthetic series are counted by the dashboards and alerts alongside real telemetry (see section 6), and the ngrok URL changes whenever the tunnel restarts. The script prints the Grafana admin password and the ngrok Basic-auth header to stdout, and passes the ngrok credential on the command line (visible in `ps`), which is acceptable on a single-user evaluation machine but not on a shared host. For a real deployment, follow the manual sections and use a TLS ingress. The script has not yet been run end to end; see [Open items](#open-items).

## 1. Prerequisites

- A gh-aw workflow with `observability.otlp` configured. Metrics are on by default when OTLP is configured (`GH_AW_OTEL_METRICS` defaults to `true`; only the literal `true` enables them).
- A Kubernetes cluster with [kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack) (Prometheus Operator, so `ServiceMonitor` works, and Grafana).
- A network path from the job to the collector. GitHub-hosted runners cannot reach a private cluster IP. Either expose the collector's OTLP/HTTP port (4318) through a TLS ingress with authentication, or run the workflow on a self-hosted runner that can reach the Service. The collector has no authentication of its own, so put it behind something that checks a header.
- Add the collector host to `network.allowed` if the workflow uses a restricted network.

```aw wrap title=".github/workflows/daily-report.md"
---
network:
  allowed:
    - "otel.example.com"
observability:
  otlp:
    endpoint:
      - url: ${{ secrets.GH_AW_OTEL_ENDPOINT }}        # e.g. https://otel.example.com
        headers:
          Authorization: ${{ secrets.GH_AW_OTEL_AUTHORIZATION }}
---
```

gh-aw appends `/v1/metrics` to the endpoint and sends OTLP/HTTP JSON by default (protobuf with `OTEL_EXPORTER_OTLP_METRICS_PROTOCOL=http/protobuf`). The collector's `otlp` HTTP receiver accepts both.

## 2. Deploy the OpenTelemetry Collector

Apply the reference manifest, which contains a ConfigMap, Deployment, Service and ServiceMonitor:

```bash
kubectl apply -f observability/collector/otel-collector.yaml
```

Edit two things first: the ServiceMonitor label `release: kube-prometheus-stack` must match your Prometheus `serviceMonitorSelector`, and the namespace (`monitoring`) must be where your stack runs or be selected by it.

The collector configuration has three settings that are easy to get wrong. Each fixes a real failure.

```yaml
processors:
  delta_to_cumulative:
    max_stale: 180m
exporters:
  prometheus:
    endpoint: 0.0.0.0:8889
    metric_expiration: 180m
    resource_constant_labels:
      included: [".*"]
```

### `delta_to_cumulative`: gh-aw emits delta temporality

The gh-aw spec (section 11.5) requires all built-in counters and histograms to use delta temporality, and `otlp_metrics.cjs` sets `aggregationTemporality: 1` (DELTA). Each job reports only what happened during that job. The Prometheus exporter exposes cumulative series. Without a conversion step, `rate()` and `increase()` return wrong values and the exporter can log "Misaligned starting timestamps". The processor sums deltas into a running total per series.

- **Processor name.** The canonical component type is `delta_to_cumulative`; `deltatocumulative` is its deprecated alias (see `processor/deltatocumulativeprocessor/metadata.yaml` in collector-contrib). The manifest uses the canonical name. Older builds that predate the rename only accept `deltatocumulative`, so if the collector refuses to start with "unknown processor", try the other spelling.
- **`max_stale`.** The processor forgets a series that sends no data for `max_stale` (default 5 minutes) and starts its running total again from the next delta. With sporadic runs that means totals restart between runs. Keep `max_stale` at least as long as `metric_expiration`. Prometheus handles a total that drops as a counter reset.
- **Replicas.** Conversion state lives in memory, so run one replica (or route each series to one replica). The manifest also sets the Deployment strategy to `Recreate`: the default `RollingUpdate` surges a second pod during a rollout, and requests split across two collectors would each accumulate only part of the deltas. A restart resets totals, which Prometheus treats as a normal counter reset.
- **Traces and logs.** gh-aw sends traces to the same endpoint (`/v1/traces`) as metrics. The manifest routes traces and logs to the `nop` exporter so the receiver accepts and discards them. Without those pipelines the receiver returns 404 for traces, the failed exports are counted in `gh_aw_otlp_export_failures_total`, and the A4 telemetry-health gate reports failures even though metrics arrive. Swap `nop` for a real exporter if you want to keep traces.
- **First observation.** A new series starts at the first delta, so `increase()` cannot see the increment that created the series. Expect a one-run undercount for brand-new label sets.

### `metric_expiration`: runs are sporadic

The Prometheus exporter drops a series that has not been updated for `metric_expiration` (default 5 minutes). Agentic workflows run on triggers, so there are often gaps of hours between updates and the series would vanish from `/metrics`, and from every dashboard, between runs. Set it longer than your longest expected quiet period. `180m` suits workflows that run at least every few hours. Raise it if yours run less often, at the cost of keeping stale series (and their memory) longer. A series that expires and returns shows as a counter reset, which is handled.

### `resource_constant_labels`: promote resource attributes

gh-aw attaches `gh-aw.repository`, `gh-aw.engine.id`, `gh-aw.workflow.name`, `github.event_name`, `github.job` and `service.name` as **resource** attributes. By default the Prometheus exporter keeps resource attributes only on a separate `target_info` series. Listing them in `resource_constant_labels` copies them onto every series, so you can filter by `gh_aw_repository` without a join. The regex `.*` includes everything; use a narrower list if cardinality is a concern (the set is bounded, see [Labels](#labels)).

## 3. Verify that metrics flow

1. Confirm the collector is running and listening.

   ```bash
   kubectl -n monitoring rollout status deploy/otel-collector
   kubectl -n monitoring logs deploy/otel-collector --tail=50
   ```

2. Trigger a gh-aw workflow run (for example `workflow_dispatch`). Metrics are exported at the end of each job, so wait for the run to finish.

3. Check the collector exposed the series (the Prometheus exporter endpoint):

   ```bash
   kubectl -n monitoring port-forward deploy/otel-collector 8889:8889 &
   curl -s localhost:8889/metrics | grep -E '^(gh_aw_|gen_ai_)' | head -20
   ```

4. Check Prometheus scrapes the collector: in the Prometheus UI under **Status > Targets**, the `otel-collector` target is `UP`. Then query:

   ```promql
   sum by (gh_aw_workflow_name, gh_aw_job_name) (gh_aw_job_duration_seconds_count)
   sum by (gen_ai_token_type) (gen_ai_client_token_usage_total)
   ```

### Troubleshooting

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| Nothing arrives at the collector | Runner cannot reach the endpoint, or the host is not in `network.allowed` | Check the job log for `[otlp]` warnings and the `gh_aw.otlp.export.failures` counter; confirm ingress and network settings. Export failures never fail the workflow. |
| Collector receives data but `/metrics` is empty | No job finished since the collector started, or metrics are disabled | Confirm `GH_AW_OTEL_METRICS` is not `false`; run another job. |
| Series appear then vanish between runs | `metric_expiration` too short | Raise it (section 2). |
| `rate()` or `increase()` is wrong or empty | Missing `delta_to_cumulative` | Add the processor to the metrics pipeline. |
| Collector exits with "unknown processor" | Older build that only knows the deprecated alias | Try `deltatocumulative`, or upgrade the image (section 2). |
| `gh_aw_otlp_export_failures_total` rises but metrics arrive | Traces posted to a receiver with no traces pipeline (404) | Keep the `traces` and `logs` pipelines from the manifest (section 2). |
| Target is `DOWN` or absent | ServiceMonitor label mismatch | Make `release:` match your Prometheus `serviceMonitorSelector`; check the Service port name is `prom`. |
| Panels count twice | Query used alias series | Use only the canonical series in [section 7](#7-metric-reference). |
| `gen_ai_invoke_agent_duration_seconds_*` is empty | Not emitted by gh-aw today | See [section 7](#metric-naming-discrepancies). |

## 4. Import the dashboards

The dashboard toolkit lives under `contrib/gh-aw/observability/grafana/` (merged in eedorenko/agentic-factory-v2#608). Paths in the rest of this guide are relative to `contrib/gh-aw/`. It provides seven dashboards organised **glance -> scan -> commit**:

| Tier | Dashboard | Question it answers |
| --- | --- | --- |
| Glance | `gh-aw / SLO Overview` | Is the fleet meeting expectations, and which factor is not? |
| Scan | `gh-aw / SLO Availability`, `Responsiveness`, `Throughput`, `Quality`, `Cost efficiency` | Which workflows violate this factor's SLOs? |
| Commit | `gh-aw / Workflow Drilldown` | Why is this workflow violating an SLO? |

Start at the overview. A telemetry-health banner and five gauges (one per factor) show the worst SLI of each factor against its SLO. Click a gauge to open the scan dashboard for that factor, then click a workflow to open the drilldown with that workflow selected.

To import:

1. In Grafana, make sure a Prometheus data source points at the Prometheus that scrapes the collector. kube-prometheus-stack provisions one by default.
2. Import each file in `observability/grafana/dashboards/` (**Dashboards > New > Import**), choosing the Prometheus data source for `$ds`, or run `GRAFANA_TOKEN=<token> gh aw observability dashboards import --url <grafana-url> --datasource-uid <uid>`, which also sets `$ds`. Import all seven: they link to each other by uid. Import overwrites dashboards that have the same uids (see the warning in section 6).
3. Set the variables: `$gh_repo` (`owner/name`, for "open in GitHub Actions" links), `$slo_window` (default `7d`), and optionally `$price_in`, `$price_out`, `$price_cache_read`, `$price_cache_write` (USD per 1M tokens, default 0) for the estimated-cost panels.
4. Optionally load `observability/grafana/alerts/alerts.rules.yml` as a Prometheus rule file (a `PrometheusRule` resource in kube-prometheus-stack).

## 5. Understand the SLOs

The dashboards start from what people relying on the fleet expect ("happiness factors"), derive a measurable SLI, and set an SLO threshold. The initial thresholds are defaults to tune after about a week of real data. Where a fixed number would be a guess, the SLO compares against the fleet's own trailing baseline.

| Factor | SLI | Meaning | SLO |
| --- | --- | --- | --- |
| Availability | A1 | Fleet liveness: jobs reported in the last 6h | >= 1 |
| | A2 | Timeout ratio: `timed_out` / non-cancelled jobs | <= 2% |
| | A3 | Silent workflows (informational) | n/a |
| | A4 | Telemetry health: OTLP export failures in 1h (trust gate) | 0 |
| Responsiveness | R1 | Agent job p95 duration | <= 20 min |
| | R2 | Agent job p50 duration (informational) | n/a |
| Throughput | T1 | Successful agent runs, 24h vs 7d daily average | >= 60% |
| | T2 | Productive (non-`noop`) safe outputs per agent run | >= 0.5 |
| Quality | Q1 | Job success ratio | >= 95% |
| | Q2 | Tool call success ratio | >= 90% |
| | Q3 | Incomplete-run rate (`report_incomplete` / agent runs) | <= 5% |
| Cost efficiency | C1 | Tokens per productive output, 7d vs 28d | <= 1.5x |
| | C2 | Burn rate: 24h tokens vs 7d daily average | <= 2x |
| | C3 | Cache hit ratio: cache-read / input tokens | >= 40% |
| | C4 | Credit-limit and rate-limit events | 0 |

Gauge colours: green is comfortable, yellow is approaching the SLO, red is breached. Tile colours in scan tables use green (met), orange (inside the amber margin) and red (breached).

**Tuning.** Every threshold, amber margin and PromQL expression lives in one table, `observability/grafana/definitions/slis.yaml`. Tiles, scan thresholds, SLO lines and alert rules are all generated from it, so change a number there and rebuild (section 6).

**Alert rules.** `alerts.rules.yml` has one rule per breached SLO: `GhAwFleetSilent` (A1), `GhAwTimedOutJobs` (A2), `GhAwTelemetryBroken` (A4), `GhAwSlowAgentJobs` (R1), `GhAwHighFailureRate` (Q1), `GhAwHighIncompleteRate` (Q3) and `GhAwTokenBurnSpike` (C2). Ratio rules also require at least 5 jobs in the window so a quiet fleet does not page. Missing is not zero: ratios use `a / (b > 0)`, so a quiet fleet shows "No data" rather than 0%.

**Token accounting.** In `gen_ai.client.token.usage`, `input` **includes** cache reads, while cache writes are a separate series. The dashboards compute non-cache input as `input - input_cache_read`, total tokens as `input + output + input_cache_write`, and bill cache reads and writes at their own price variables. This follows `model_costs.cjs`. Whether `input` includes cache reads depends on the provider; the dashboards assume it does (Anthropic, OpenAI, Azure OpenAI, GitHub Copilot).

## 6. Development workflow

Run these from `contrib/gh-aw/` in a full checkout of this repository. The dashboard commands are the experimental `gh aw observability dashboards` CLI (Go); the seeder and smoke test are zero-dependency Node.js scripts (Node 18+).

- **Customize dashboards.** Edit `observability/grafana/definitions/*.yaml` (never the generated JSON), then run `gh aw observability dashboards build --definitions observability/grafana/definitions`. Without `--definitions`, every `dashboards` subcommand reads the definition set embedded in the `gh aw` binary, so your edits are not applied. `dashboards build --check` (also with `--definitions`) fails when the committed dashboards or alerts are stale, and `dashboards validate --definitions observability/grafana/definitions` checks the definitions against their schemas.
- **Tests.** `go test ./pkg/cli/observability/` fails when the committed dashboards or alert rules are stale and checks the definitions against the schemas. (The repository-root `npm test` does not cover the dashboards.)
- **Synthetic data.** To try the dashboards without live runs, run `node observability/grafana/tools/seed-metrics.mjs [--port 9101]` and scrape `<host>:9101/metrics`. Do **not** add that scrape job to the Prometheus that serves your real SLOs and alerts: the dashboard and alert queries aggregate across all series and do not filter on the scrape `job` label, so synthetic runs and tokens would be counted as real. Use a separate, disposable Prometheus instance and a Grafana data source that points at it.
- **Smoke test.** Against a live Grafana and Prometheus. Without `--no-import` the script imports the dashboards with their original uids and `overwrite: true`. Grafana uids are organisation-wide, so the "gh-aw (test)" folder does not isolate them: an import would overwrite and move any existing dashboards with those uids, including local customisations. Run the default import mode only against a disposable Grafana. Against a live installation, pass `--no-import` (it runs the queries against the dashboards already imported):

  ```bash
  # Live Grafana: do not import, only run the queries
  GRAFANA_URL=https://<host> GRAFANA_TOKEN=<service-account-token> PROM_DS_UID=<datasource-uid> \
    node observability/grafana/tools/smoke-test.mjs --no-import

  # Disposable Grafana only: imports the dashboards (overwrite: true), then runs the queries
  GRAFANA_URL=http://localhost:3000 GRAFANA_TOKEN=<service-account-token> PROM_DS_UID=<datasource-uid> \
    node observability/grafana/tools/smoke-test.mjs
  ```

  By default it imports the dashboards into a "gh-aw (test)" folder (see the warning above), runs every panel and variable query, and prints `OK`, `NO DATA` or `ERROR` per query, then checks which expected metric names exist. It exits non-zero on any `ERROR`. `NO DATA` is expected for Tier B panels. It verifies that queries run, not how panels look; check layout in the Grafana UI.

## 7. Metric reference

### What gh-aw emits and what Prometheus shows

The Prometheus exporter turns `.` into `_`, appends the unit (`s` becomes `_seconds`), drops curly-brace units such as `{token}`, and appends `_total` to counters. Histograms expand to `_bucket`, `_count` and `_sum`.

| OTEL metric | Type | Prometheus series | Notes |
| --- | --- | --- | --- |
| `gh_aw.job.duration` | histogram, `s` | `gh_aw_job_duration_seconds_{bucket,count,sum}` | Every job. `_count` doubles as the job counter. |
| `gh_aw.job.errors` | counter | `gh_aw_job_errors_total` | Only for `failure`, `timed_out`, `cancelled`. |
| `gen_ai.client.token.usage` | counter, `{token}` | `gen_ai_client_token_usage_total{gen_ai_token_type=...}` | One series per type. See below. |
| `gh_aw.agent.turns` | histogram, `{turn}` | `gh_aw_agent_turns_{bucket,count,sum}` | Reuses seconds-shaped default buckets. |
| `gh_aw.tool_calls` | counter | `gh_aw_tool_calls_total{gh_aw_tool_status="ok"\|"error"}` | |
| `gh_aw.workflow.output.items` | counter | `gh_aw_workflow_output_items_total{gh_aw_safe_output_type=...}` | |
| `gh_aw.ai.credits.limit_exceeded` | counter | `gh_aw_ai_credits_limit_exceeded_total` | |
| `gh_aw.ai.credits.rate_limit_errors` | counter | `gh_aw_ai_credits_rate_limit_errors_total` | |
| `gh_aw.otlp.export.failures` | counter | `gh_aw_otlp_export_failures_total` | Only sent to endpoints that accepted the batch. |

Histograms use the default explicit buckets `1, 5, 15, 30, 60, 120, 300, 600, 1800, 3600`.

### Metric naming discrepancies

1. **Tokens are one metric with a type label, not four metrics.** gh-aw emits `gen_ai.client.token.usage` with attribute `gen_ai.token.type`, which becomes `gen_ai_client_token_usage_total{gen_ai_token_type="input"}`. There are no `gen_ai_client_inference_usage_*_tokens_total` series. (The reference page in current gh-aw sources lists the right metric name. The `inference.usage` names came from earlier docs and dashboard assumptions.)
2. **Cache token type values are `input_cache_read` and `input_cache_write`**, not `cache_read` and `cache_write`. A filter on the shorter names matches nothing and silently hides cache usage.
3. **Compatibility aliases duplicate the data.** The exporter also emits `gh_aw.run.duration`, `gh_aw.run.errors`, `gh_aw.tokens.{input,output,cache_read,cache_write}` and `gh_aw.safe_outputs` with the same values. Summing an alias with its canonical metric double-counts. Query one family only. `gh_aw.run.*` also uses the run result rather than the job result, so it is not interchangeable with `gh_aw.job.*`.
4. **Output items are `gh_aw.workflow.output.items`** (dot between `output` and `items`), giving `gh_aw_workflow_output_items_total`.
5. **`gh_aw.ai.credits.usage` is defined in the spec but not emitted.** Credit panels that need it are Tier B and show no data.
6. **`gen_ai.invoke_agent.duration` is not emitted by `otlp_metrics.cjs`.** The #608 dashboards query `gen_ai_invoke_agent_duration_seconds_*` (including an `error_type` label) for the agent-failure breakdown in the drilldown. In the gh-aw sources checked for this guide, no code or doc emits that metric. Those panels show "No data" unless your engine or collector produces it. Confirm against live Prometheus and, if it never appears, treat it as a dashboard gap to fix or an upstream metric to propose.
7. **Delta temporality.** The spec and emitter use delta. If your own inspection of the collector shows cumulative data, something upstream already converts it; `delta_to_cumulative` is harmless in that case.
8. **Zero token values are emitted.** A zero-valued token series means zero reported usage, not missing data.

### Labels

Data-point attributes become labels with `.` and `-` replaced by `_`:

| Attribute | Prometheus label | Present on |
| --- | --- | --- |
| `gh-aw.workflow.name` | `gh_aw_workflow_name` | all gh-aw metrics |
| `gh-aw.job.name` | `gh_aw_job_name` | all gh-aw metrics |
| `cicd.pipeline.task.run.result` | `cicd_pipeline_task_run_result` | job duration and errors |
| `gh-aw.engine.id` | `gh_aw_engine_id` | job duration, tokens |
| `gen_ai.request.model` | `gen_ai_request_model` | job duration, tokens |
| `gen_ai.token.type` | `gen_ai_token_type` | tokens |
| `gh-aw.tool.status` | `gh_aw_tool_status` | tool calls |
| `gh-aw.safe_output.type` | `gh_aw_safe_output_type` | output items |

With `resource_constant_labels` you also get `gh_aw_repository`, `github_event_name`, `github_job` and `service_name`. Run IDs, commit SHAs, actors and other per-run identifiers are never metric dimensions, so dashboards cannot link to a single run; they link to the workflow's run list.

## Open items

- **Clean-cluster test (acceptance criterion).** Someone with cluster access must run sections 2 to 4 from scratch and record the result. Confirm the delta-to-cumulative processor name for the collector image used, the ServiceMonitor selector, and that the dashboards show data after a real run.
- **`gen_ai.invoke_agent.duration`.** Confirm whether it appears in real Prometheus data (section 7, item 6).
- **Quickstart script.** `observability/quickstart.sh` passed `bash -n` and `shellcheck`, but has not been run against a real cluster or ngrok account. Run it once on a clean machine and record the result.
- **Dashboard toolkit.** Section 4 uses the toolkit merged in eedorenko/agentic-factory-v2#608. The quickstart reads it from `contrib/gh-aw/observability/grafana/` and has not been run against it on a real cluster.
