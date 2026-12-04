# Definitions

Declarative input for the dashboard generator. Nothing here is code.

| File | Holds |
| --- | --- |
| `slis.yaml` | Happiness factors, the SLI table (PromQL, SLO, amber margin, unit) and alert rules |
| `dashboards.yaml` | Dashboard structure: which panels, in which order, linking where |

The metric and label name map (a collector-mapping fix is one line there) is `metricDefs` and the `label*` constants in `pkg/cli/observability/templates.go`.

`gh aw observability dashboards generate` reads the two YAML files and writes
`dashboards/*.json` and `alerts/alerts.rules.yml`. Structure: `../schemas/slis.schema.json` and `../schemas/dashboards.schema.json` (JSON Schema Draft-07; point an editor's YAML language server at them for completion. The prototype loader validates the definition files against them; the Go `validate` command will too). Field-by-field description: the header of each YAML file and
section 4 of `specs/grafana-dashboards-spec.md`.

## PromQL templates

An `expr` is PromQL text with `{{function arg ...}}` calls that the generator expands. Calls nest.
Arguments are separated by whitespace:

- `key=value`, `key!=value`: a label matcher (or an option, see each function)
- `{{...}}`: a nested call
- `"..."`: a PromQL fragment, for arithmetic around a call, for example `"{{jobs window=7d}} / 7"`

The caller, not the template, decides the scope. At fleet level there is no filter and one value. In a scan
table the dashboard's `$workflow` filter is added and the result is grouped by workflow. The same SLI
template serves both.

Label names: `workflow`, `job`, `engine`, `model`, `result`, `tool_status`, `output_type`, `error_type`,
`token_type`, `le`. Metric keys are the keys of `metricDefs` in `pkg/cli/observability/templates.go`.

Options shared by the series functions: `window=W` (a range such as `6h`, `$slo_window`, `$__range`),
`by=a,b` (group by these labels; `by=none` forces one value), `fn=rate` (use `rate()` over
`$__rate_interval` instead of `increase()`).

| Function | Expands to |
| --- | --- |
| `{{series KEY [_suffix] [matchers] [options]}}` | A summed counter delta or rate for the metric `KEY`; `_suffix` selects `_count`, `_bucket` or `_sum` of a histogram |
| `{{jobs [matchers] [options]}}` | Job completions (`gh_aw_job_duration_seconds_count`) |
| `{{outputs [type=T] [options]}}` | Safe-output items; `type` is the safe-output type |
| `{{tool_calls [status=ok] [options]}}` | Tool calls; `status` is `ok` or `error` |
| `{{tokens type=T [options]}}` | Tokens of one type: `input`, `output`, `cache_read`, `cache_write` |
| `{{total_tokens [window=W] [by=...]}}` | `input + output + cache_write`. `input` already includes cache reads, so cache reads are not added again |
| `{{non_cache_input [fn=rate] [window=W]}}` | `input - cache_read`, floored at 0 |
| `{{cost [fn=rate] [window=W]}}` | Estimated USD from the `$price_*` variables (per 1M tokens); per hour with `fn=rate` |
| `{{quantile PHI [metric=M] [fn=rate] [window=W] [by=...] [matchers]}}` | `histogram_quantile` over a histogram (`jobDuration` by default, also `agentDuration`, `agentTurns`) |
| `{{active_workflows window=W}}` | Number of workflows with at least one job in the window |
| `{{otlp_failures [default_window=W]}}` | OTLP export failures (never workflow-scoped) |
| `{{ratio NUM DEN}}` | `NUM / DEN`, "No data" when `DEN` is 0, a real 0 when `NUM` is absent and `DEN` is positive |
| `{{ratio_strict NUM DEN}}` | `NUM / DEN`, "No data" when `DEN` is 0 or `NUM` is absent. Use it when `NUM` is a metric that may not be emitted (Tier B), so a missing series never reads as a healthy 0 |
| `{{or_zero EXPR}}` | `EXPR or vector(0)` at fleet level, so "series absent" counts as 0 events |
| `{{round EXPR}}` | `round(EXPR)` |
| `{{per_hour EXPR}}` | `EXPR * 3600`, for per-second rates |

Examples from `slis.yaml`:

```yaml
expr: "{{ratio {{jobs result=timed_out}} {{jobs result!=cancelled}}}}"       # A2
expr: "{{ratio {{total_tokens window=1d}} \"{{total_tokens window=7d}} / 7\"}}"  # C2 (quoted form)
expr: "{{quantile 0.95 job=agent}}"                                          # R1
```

A typo in a function name, label, metric key or option fails generation (and `npm test`) with the file and
the offending SLI or panel.

## Adding things

- A new SLI: add an entry to `slis.yaml`, then list it on its factor's scan dashboard in `dashboards.yaml`
  (a `table` or `timeseries` panel with `slis: [ID]`). Thresholds, SLO lines and alerts follow from the entry.
- A new panel: add it to `dashboards.yaml` with `targets`. Run `gh aw observability dashboards generate`.
- A new template function: add it to `pkg/cli/observability/templates.go`, document it in the table above, and add a unit test
  in `pkg/cli/observability/definitions_test.go` (a test fails when a function is undocumented).
