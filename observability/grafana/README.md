# gh-aw Grafana dashboards

SLO/SLI-driven Grafana dashboards for the OpenTelemetry metrics emitted by gh-aw
(see `specs/grafana-dashboards-spec.md` for the design). Dashboards start from what
operators of agentic workflows expect (happiness factors), derive measurable SLIs and SLO
thresholds, and are organised **glance -> scan -> commit**.

| Tier | Dashboard | Question |
| --- | --- | --- |
| Glance | `gh-aw / SLO Overview` | Is the fleet meeting expectations right now, and which factor is not? |
| Scan | `gh-aw / SLO Availability` | Are workflows running, or stuck or dead? Which ones time out? |
| Scan | `gh-aw / SLO Responsiveness` | Which workflows are slow? |
| Scan | `gh-aw / SLO Throughput` | Is work getting done, relative to the fleet's own baseline? |
| Scan | `gh-aw / SLO Quality` | Which workflows fail, error, or end incomplete? |
| Scan | `gh-aw / SLO Cost efficiency` | Which workflows burn tokens without matching output? |
| Commit | `gh-aw / Workflow Drilldown` | Why is this workflow violating an SLO? |

Start at the overview: a telemetry-health banner and one stat per happiness factor (Availability,
Responsiveness, Throughput, Quality, Cost efficiency). Each stat shows that factor's primary SLI against its
SLO: green (met), orange (inside the amber margin) or red (breached). The other SLIs of a factor are on its
scan dashboard, so green on the overview means the primary SLIs are met, not that every SLI is. Click a stat
to scan which workflows violate that factor's SLOs, then click a workflow to drill down. The SLI table and
thresholds are in `definitions/slis.yaml` and tabulated in the spec.

## Layout

```
definitions/slis.yaml            the SLI table (factor, PromQL template, SLO, amber margin, alert): source of
                                 truth for stats, thresholds, SLO lines and alerts. Edit thresholds here.
definitions/dashboards.yaml      dashboard structure: panels, order, links (declarative)
definitions/README.md            the {{template}} vocabulary used by `expr` fields
definitions/common.mjs           metric name map, labels, variables
schemas/*.schema.json            JSON Schemas (Draft-07) for slis.yaml and dashboards.yaml, checked on every load
dashboards/*.json                generated, importable into Grafana (do not edit by hand)
alerts/alerts.rules.yml          generated Prometheus alert rules, one per breached SLO
tools/generate.mjs               YAML definitions -> dashboards and alerts (`--check` fails when stale)
tools/definitions.mjs            loads and validates the YAML, derives SLI-driven panels
tools/templates.mjs              expands {{template}} calls into PromQL
tools/yaml-lite.mjs              dependency-free parser for the YAML subset the definitions use
tools/schema-lite.mjs            dependency-free JSON Schema (draft-07 subset) checker used for the schemas
tools/smoke-test.mjs             human-run: import into Grafana and run every query
tools/seed-metrics.mjs           SYNTHETIC data server for trying the dashboards without real telemetry
METRICS-PROPOSAL.md              upstream metric gaps (G1-G4)
```

Edit a definition, then run `node observability/grafana/tools/generate.mjs`. `npm test` fails
if the committed JSON or alert rules are stale. The generator reads plain YAML, so a future
`gh aw observability dashboards generate` can use the same definition files.

## Prerequisites

### 1. Collector: convert delta to cumulative

gh-aw emits **delta** temporality. Without a delta-to-cumulative step before the Prometheus
exporter, `rate()` and `increase()` return wrong values (and the exporter may report
"Misaligned starting timestamps"). Minimal working collector config:

```yaml
receivers:
  otlp:
    protocols:
      grpc: { endpoint: 0.0.0.0:4317 }
      http: { endpoint: 0.0.0.0:4318 }
processors:
  delta_to_cumulative:      # confirmed on otelcol-contrib v0.164.0; other builds may call it `deltatocumulative`
exporters:
  prometheus:
    endpoint: 0.0.0.0:8889
service:
  pipelines:
    metrics:
      receivers: [otlp]
      processors: [delta_to_cumulative]
      exporters: [prometheus]
```

> Use the processor name your collector build accepts.

### 2. Metric name mapping

The Prometheus exporter turns dots into `_`, appends unit suffixes and `_total` for counters.
The dashboards use only these canonical series:

| OTEL metric | Prometheus series | Tier |
| --- | --- | --- |
| `gh_aw.job.duration` | `gh_aw_job_duration_seconds_{bucket,count,sum}` | A |
| `gh_aw.job.errors` | `gh_aw_job_errors_total` | A |
| `gh_aw.agent.turns` | `gh_aw_agent_turns_{bucket,count,sum}` | A |
| `gen_ai.invoke_agent.duration` | `gen_ai_invoke_agent_duration_seconds_{bucket,count,sum}` | A |
| `gh_aw.tool_calls` | `gh_aw_tool_calls_total` | A |
| `gh_aw.workflow.output_items` | `gh_aw_workflow_output_items_total` | A |
| `gen_ai.client.token.usage` | `gen_ai_client_token_usage_total{gen_ai_token_type="input"\|"output"\|"input_cache_read"\|"input_cache_write"}` | A |
| `gh_aw.ai.credits.limit_exceeded`, `.rate_limit_errors` | `gh_aw_ai_credits_{limit_exceeded,rate_limit_errors}_total` | A |
| `gh_aw.otlp.export.failures` | `gh_aw_otlp_export_failures_total` | A |
| `gh_aw.ai.credits.usage` | `gh_aw_ai_credits_usage_total` | **B: not emitted yet** |

Your collector may also expose alias or compat series (`gh_aw_run_duration_seconds_*`,
`gh_aw_safe_outputs_total`, `gen_ai_client_inference_usage_*_total`, `gh_aw_tokens_*_total`). The
dashboards never use them, because summing them double-counts. If your mapping differs, change
the one name map in `definitions/common.mjs` and regenerate.

Token contract (same as gh-aw `model_costs.cjs`): `input` **includes** cache reads, while cache writes are a separate series. Panels subtract cache reads from input for the non-cache view, add cache writes to the total, and bill cache reads and writes at their own price variables.

## Import

1. Create a Prometheus data source in Grafana.
2. Import each file in `dashboards/` (Dashboards > New > Import), or use the API
   (`tools/smoke-test.mjs` does this for you). Pick the Prometheus data source for `$ds`.
3. Set the dashboard variables:
   - `$gh_repo` (`owner/name`) powers the "open in GitHub Actions" links. Metrics carry no run
     ids, so links open the workflow's run list, not a single run.
   - `$slo_window` (default `7d`) is the window the SLIs are evaluated over.
   - `$price_in`, `$price_out`, `$price_cache_read`, `$price_cache_write` (USD per 1M tokens,
     default 0) drive the optional estimated-cost panels.
4. Optional: load `alerts/alerts.rules.yml` as a Prometheus rule file.

The dashboards link to each other by uid and share the `gh-aw` tag, so import all seven.

## Design rules

- Every panel traces to a happiness factor, SLI and SLO; its description states the question it
  answers, the SLI id, the SLO, its metric tier and which variables it ignores.
- Glance is fleet level (ignores `$workflow`), has six panels (banner plus one stat per factor) and fits one screen. Tier B (spec-only) metrics
  sit in a collapsed row in the drilldown and have no alerts.
- Missing is not zero: ratios use `a / (b > 0)`, so a quiet fleet shows "No data", not 0%.
- SLIs use `$slo_window`; trends use `$__rate_interval`.
- Relative SLOs (throughput, token burn) compare against the fleet's own trailing baseline
  because there is no agreed absolute budget yet. Tune the absolute thresholds after a week of
  real data.

## Validating against a live Grafana and Prometheus

```
GRAFANA_URL=https://<host> GRAFANA_TOKEN=<service-account-token> PROM_DS_UID=<datasource-uid> \
  node observability/grafana/tools/smoke-test.mjs
```

It imports the dashboards into a "gh-aw (test)" folder, runs every panel and variable query
through `/api/ds/query`, and prints `OK`, `NO DATA` or `ERROR` per query (Tier B `NO DATA` is
expected), then checks which expected metric names exist in Prometheus. It exits non-zero on any
`ERROR`. Use `--no-import` to only run queries, `--folder "name"` to pick the folder.

To exercise the panels without real telemetry, run `tools/seed-metrics.mjs` and add a Prometheus
scrape job for `<host>:9101`. The data is synthetic.

The smoke test checks that queries run, not how panels look; check layout in the Grafana UI.
