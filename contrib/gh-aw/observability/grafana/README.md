# gh-aw Grafana dashboards

SLO/SLI-driven Grafana dashboards for the OpenTelemetry metrics emitted by gh-aw
(see `specs/grafana-dashboards-spec.md` for the design). All paths in this document are relative to the gh-aw root, which is `contrib/gh-aw/` in the `agentic-factory-v2` repository. Dashboards start from what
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
| Commit | `gh-aw / Workflow Drilldown` | Which job or model is behind this workflow's SLO violation? |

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
schemas/*.schema.json            JSON Schemas (Draft-07) for slis.yaml and dashboards.yaml, validated by the prototype loader; for editors and the Go `validate`
dashboards/*.json                generated, importable into Grafana (do not edit by hand)
alerts/alerts.rules.yml          generated Prometheus alert rules, one per breached SLO
tools/cli.mjs                    reference `gh aw observability dashboards generate | validate | import`
tools/generate.mjs               the engine: definitions -> dashboard JSON (pure functions)
tools/definitions.mjs            loads and validates the YAML, derives SLI-driven panels, dashboard variables
tools/templates.mjs              expands {{template}} calls into PromQL; the metric and label name map
tools/grafana.mjs                Grafana HTTP client used by `import` and the smoke test
tools/yaml-lite.mjs, schema-lite.mjs   dependency-free YAML subset parser and JSON Schema (Draft-07 subset) checker
tools/smoke-test.mjs             human-run: import into Grafana and run every query (wraps grafana.mjs)
tools/seed-metrics.mjs           SYNTHETIC data server for trying the dashboards without real telemetry
METRICS-PROPOSAL.md              upstream metric gaps (G1-G4)
```

Edit a definition, then run `node observability/grafana/tools/cli.mjs dashboards generate`. `npm test` fails
if the committed JSON or alert rules are stale (`dashboards generate --check` does the same in CI). The prototype
CLI mirrors the experimental `gh aw observability dashboards` command of the spec (section 8); the Go
implementation is a separate step.

## Command line

```
node observability/grafana/tools/cli.mjs dashboards generate [--definitions <dir>] [--output <dir>] [--check]
node observability/grafana/tools/cli.mjs dashboards generate --init-definitions <dir> [--force]
node observability/grafana/tools/cli.mjs dashboards validate [--definitions <dir>] [--json]
GRAFANA_TOKEN=... node observability/grafana/tools/cli.mjs dashboards import --url <url> --datasource-uid <uid> \
  [--folder <title>] [--definitions <dir>] [--from <dir>] [--dry-run] [--verify] [--allow-insecure-http]
```

Exit codes: 0 success, 1 validation, generation or import failure, 2 usage error. Every run prints an
`Experimental:` notice on stderr. `--output` defaults to the `observability/grafana` directory that contains the tool, whatever the working directory. The Grafana token is read from
`GRAFANA_TOKEN` only; `--url` and `--datasource-uid` default to `GRAFANA_URL` and `PROM_DS_UID`.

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
the one name map (`METRICS` in `tools/templates.mjs`) and regenerate.

Token contract (same as gh-aw `model_costs.cjs`): `input` **includes** cache reads, while cache writes are a separate series. Panels subtract cache reads from input for the non-cache view, add cache writes to the total, and bill cache reads and writes at their own price variables.

## Import

1. Create a Prometheus data source in Grafana.
2. Import each file in `dashboards/` (Dashboards > New > Import), or run
   `dashboards import` (see Command line), which also sets the Prometheus data source for `$ds`. Pick the Prometheus data source for `$ds` when importing by hand.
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
GRAFANA_TOKEN=<service-account-token> \
  node observability/grafana/tools/cli.mjs dashboards import --url https://<host> --datasource-uid <datasource-uid> \
  --folder "gh-aw (test)" --verify
```

`import` creates the folder if needed, imports every dashboard (overwriting by uid, so reruns are safe), then
`--verify` runs every panel and variable query through `/api/ds/query` and prints `OK`, `NO DATA` or `ERROR` per
query (Tier B `NO DATA` is expected) and checks which expected metric names exist in Prometheus. It exits 1 on any
`ERROR`. `--dry-run` lists what would be imported without any network request. The older
`GRAFANA_URL=... GRAFANA_TOKEN=... PROM_DS_UID=... node observability/grafana/tools/smoke-test.mjs [--no-import] [--folder "name"] [--allow-insecure-http]`
runs the same code and defaults to the "gh-aw (test)" folder.

To exercise the panels without real telemetry, run `tools/seed-metrics.mjs` and add a Prometheus
scrape job for `<host>:9101`. The data is synthetic.

The smoke test checks that queries run, not how panels look; check layout in the Grafana UI.
