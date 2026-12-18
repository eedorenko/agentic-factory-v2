---
title: Grafana Dashboards for gh-aw OTEL Metrics Specification
description: Formal W3C-style specification for the SLO/SLI-driven Grafana dashboards, SLI definitions and alert rules generated from gh-aw OpenTelemetry metrics
sidebar:
  order: 1010
---

# Grafana Dashboards for gh-aw OTEL Metrics Specification

**Version**: 0.4.0
**Status**: Working Draft
**Latest Version**: https://github.com/github/gh-aw/blob/main/specs/grafana-dashboards-spec.md
**Editors**: GitHub gh-aw Team (GitHub, Inc.)
**Publication Date**: 2026-12-17

---

## Abstract

This specification defines how GitHub Agentic Workflows (gh-aw) operators observe a fleet of agentic workflows with Grafana. Observability has two dimensions: measuring and monitoring, done with metrics, and troubleshooting, done with logs and traces. This specification covers the first dimension only. It defines a declarative data model, in two YAML files with published JSON Schemas, for service level indicators (SLIs), service level objectives (SLOs), dashboards and alert rules. It also defines the processing model that turns those files into importable Grafana dashboard JSON and Prometheus alert rules, and the three-tier dashboard structure (glance, scan, commit) that the generator produces. It defines the experimental `gh aw observability dashboards` command group (`build`, `extract`, `validate`, `deploy`) that runs the processing model, publishes the result to Grafana and recovers definitions from edited dashboards.

Dashboards start from what the consumers of gh-aw workflows expect (happiness factors) rather than from the list of available metrics. Every panel traces to a happiness factor, an SLI and an SLO. The source metrics are those emitted by gh-aw as OpenTelemetry metrics (`specs/otel-observability-spec.md`) and exported to Prometheus.

## Status of This Document

This is a Working Draft proposed to the `github/gh-aw` maintainers for review before implementation in gh-aw. It is self-contained: the data model, template vocabulary, source metrics, dashboards, alert rules, command line interface and compliance tests are all defined in this document. It is expected to change with maintainer feedback and with operational experience.

The `gh aw observability dashboards` command group (section 8) is a core deliverable of this proposal, not a later phase, and it is **experimental**: its flags, output and the definition schemas may change without notice until the experimental marker is removed. The command is implemented in Go (`pkg/cli/observability/`) with no Node.js dependency; its output is compared with committed golden files (OBS-034). SLO thresholds in this version are initial defaults chosen without a measured baseline (see OBS-030).

**Governance**: This specification is maintained by the GitHub gh-aw Team. Feedback and errata should be submitted as issues to the `github/gh-aw` repository.

---

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Terminology](#3-terminology)
4. [Data Model](#4-data-model)
5. [Processing Model](#5-processing-model)
6. [Dashboard Specification](#6-dashboard-specification)
7. [Alert Rules](#7-alert-rules)
8. [Command Line Interface](#8-command-line-interface)
9. [Security Considerations](#9-security-considerations)
10. [Compliance Testing](#10-compliance-testing)
11. [References](#11-references)
- [Appendix A: Source Metrics](#appendix-a-source-metrics)
- [Appendix B: Proposed Upstream Metric Changes](#appendix-b-proposed-upstream-metric-changes)
- [Change Log](#change-log)

---

## 1. Introduction

### 1.1 Purpose

Observability of a fleet of agentic workflows has two dimensions:

1. **Measuring and monitoring**: define what "expected behavior" means for the consumers of the fleet, instrument it with metrics, monitor those metrics against thresholds, and detect when the expectation is violated.
2. **Troubleshooting**: when monitoring detects a violation, drill down with correlated logs and distributed traces to identify the root cause.

Measuring and monitoring is done with **metrics**. Troubleshooting is done with **logs and traces**. This specification builds the measuring and monitoring layer only: metrics-based dashboards and alerts. It is not the full observability stack. Troubleshooting with logs and traces is a separate future effort (section 1.2). The framing follows [SLO-OBSERVABILITY] (https://learn.microsoft.com/en-us/azure/iot-edge/how-to-observability).

The first dimension is why this specification defines happiness factors, SLIs and SLOs. A happiness factor states what consumers expect, an SLI measures it, and an SLO says how much of it is enough. Without them a dashboard is a set of numbers with no meaning: nothing says whether a value is good or bad. A dashboard organised by metric answers "what is emitted?"; a dashboard organised by happiness factor answers "are the people relying on this fleet satisfied, and if not, where do I look?".

The glance, scan and commit tiers are a monitoring pattern. All three are metrics-based:

| Tier | Dimension | Question |
|------|-----------|----------|
| **Glance** | Monitoring | Is the fleet meeting expectations right now? |
| **Scan** | Monitoring | Which workflows are not meeting them, and since when? |
| **Commit** | Monitoring | Which workflow, job or model is behind the violation, and what do its metrics show? |

Glance and scan detect and localise a violation of an SLO. Commit gets close to the root cause using metrics. Finding the "why" needs logs and traces, which are out of scope. Alert rules (section 7) extend monitoring to times when nobody is looking at a dashboard. The methodology follows [SLO-OBSERVABILITY].

This specification applies it to the metrics gh-aw emits:

1. **Glance**: one screen answers "is everything OK?".
2. **Scan**: one dashboard per happiness factor answers "which workflows violate the SLO, and since when?".
3. **Commit**: one dashboard answers "which workflow, job or model is behind the violation?", using metrics only.

### 1.2 Scope

This specification covers:

- The SLI definition file (`slis.yaml`) and the dashboard definition file (`dashboards.yaml`), and their JSON Schemas (`slis.schema.json`, `dashboards.schema.json`)
- The PromQL template vocabulary used by SLI and panel expressions
- The generator that produces Grafana dashboard JSON (schema 39) and Prometheus alert rules
- The structure, panels, variables and links of the seven generated dashboards
- The generated alert rules
- The experimental `gh aw observability dashboards` command group: `build`, `extract`, `validate` and `deploy` (section 8)
- The source metrics the dashboards consume (Appendix A) and the upstream metric gaps found (Appendix B)
- Conformance requirements and test procedures

This specification does NOT cover:

- The emission of metrics by gh-aw (see `specs/otel-observability-spec.md`)
- The OpenTelemetry collector or Prometheus deployment, beyond the prerequisites in section 9.3
- Troubleshooting with logs and traces, and log or trace dashboards. Only metrics-based monitoring is covered; `gh aw observability logs` and `traces` are possible future command groups
- Signals that are not OpenTelemetry metrics, such as issue-board dwell time or rework cycles (Appendix B)
- Provisioning Grafana, its data sources or its authentication

### 1.3 Design Goals

1. **Factor first.** Panels MUST derive from happiness factors, not from metric names.
2. **One source of truth.** A threshold change MUST be one edit and MUST update tiles, table colours, SLO lines and alert rules together.
3. **Declarative.** Definitions MUST be data (YAML), so a tool other than the reference generator can read them.
4. **Honest about missing data.** A quiet fleet MUST show "No data", not a healthy-looking zero.
5. **Prometheus metrics only.** SLIs MUST NOT depend on data that is not an exported OTEL metric.

---

## 2. Conformance

### 2.1 Conformance Classes

This specification defines three conformance classes:

- A **conforming definition set** is a pair of YAML files (`slis.yaml`, `dashboards.yaml`) that validates against the JSON Schemas of section 4.3 and satisfies the requirements of section 4.
- A **conforming generator** reads a conforming definition set and satisfies the requirements of sections 5 to 7 and 9. The generated dashboards and alert rules MUST satisfy sections 6 and 7.
- A **conforming command** is an implementation of `gh aw observability dashboards` that satisfies section 8 and uses a conforming generator.

### 2.2 Requirements Notation

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

Normative requirements are additionally identified by a short requirement code of the form **OBS-NNN** (for example **OBS-001**). These codes are the stable identifiers used in the compliance testing section.

### 2.3 Compliance Levels

| Level | Description | Requirements |
|-------|-------------|--------------|
| **Level 1: Core** | Valid definitions and correct generated output | All MUST/SHALL requirements |
| **Level 2: Production** | Safe to operate against a real fleet | All Level 1 requirements + all SHOULD requirements |

---

## 3. Terminology

**Happiness factor**: What the consumers of a gh-aw workflow fleet expect, stated in plain language. This specification defines five: Availability, Responsiveness, Throughput, Quality and Cost efficiency.

**SLI (service level indicator)**: A measurable ratio, quantile or count, expressed as PromQL, that indicates whether a happiness factor is met. Identified by a letter and a number (`A2`, `R1`).

**SLO (service level objective)**: A threshold on an SLI that represents "meeting expectations". An SLO is a **floor** (`dir: min`, higher is better) or a **ceiling** (`dir: max`, lower is better).

**Amber margin**: A second threshold beyond the SLO. A value between the SLO and the amber margin is "inside the margin" (orange); a value beyond the amber margin breaches (red).

**Informational SLI**: An SLI with no SLO, shown next to a related SLI for context.

**Fleet scope / workflow scope**: The two scopes an SLI query is evaluated at. Fleet scope has no workflow filter and returns one value. Workflow scope adds the dashboard's `$workflow` filter and groups by workflow.

**Glance, scan, commit**: The three dashboard tiers (section 6).

**Trust gate**: An SLI (A4, telemetry health) that, when breached, means every other SLI may be understated.

**Tier A / Tier B metric**: Tier A metrics are emitted by gh-aw today. Tier B metrics are defined by the gh-aw OTEL specification but not yet emitted; panels on them are kept in a collapsed row and have no alerts.

**Template call**: A `{{function arg ...}}` expression inside a PromQL string that the generator expands (section 5.2).

**Definition set**: `slis.yaml` and `dashboards.yaml` together.

**Output directory**: The directory `gh aw observability dashboards build` writes to; it holds `dashboards/*.json` and `alerts/alerts.rules.yml`.

**Monitoring / troubleshooting**: The two dimensions of observability (section 1.1). Monitoring, done with metrics, detects that an SLO is violated and localises it. Troubleshooting, done with logs and traces, finds the root cause and is out of scope.

**Definition schema**: A JSON Schema (Draft-07) that describes the structure of one definition file (section 4.3).

**Experimental**: A command or feature whose interface may change or be removed without a deprecation period (section 8.1).

---

## 4. Data Model

Both files are YAML documents, each described by a JSON Schema (section 4.3). Unknown fields at any level MUST be rejected (OBS-001). In the gh-aw repository the default definition set is embedded in the `gh` extension and can be exported with `gh aw observability dashboards build --init-definitions <dir>` (section 8.2); a user-supplied set is read from the directory given by `--definitions`.

### 4.1 SLI Definition File (`slis.yaml`)

```yaml
factors:
  availability:
    label: Availability
    happy: workflows run when triggered and are not stuck or dead
    dashboard: gh-aw-slo-availability   # uid of the factor's scan dashboard

slis:
  - id: A2
    factor: availability
    title: Timeout ratio
    definition: jobs ending timed_out / non-cancelled jobs
    unit: percentunit
    dir: max            # lower is better (ceiling SLO)
    slo: 0.02
    amber: 0.04
    expr: "{{ratio {{jobs result=timed_out}} {{jobs result!=cancelled}}}}"
    alert:
      name: GhAwTimedOutJobs
      window: 6h
      for: 15m
      severity: warning
      min_jobs: 5
      min_jobs_where: result!=cancelled
      summary: gh-aw timeout ratio above the 2% SLO
      description: Jobs are hitting their timeout.
```

**Factor fields** (all REQUIRED): `label`, `happy`, `dashboard`.

**SLI fields**:

| Field | Required | Description |
|-------|----------|-------------|
| `id` | yes | One uppercase letter and a number, unique (OBS-002) |
| `factor` | yes | A key under `factors` |
| `title`, `definition`, `unit`, `expr` | yes | Short name, one-sentence meaning, Grafana unit, PromQL template |
| `suffix` | no | Text appended to a `none` unit, for example `×` |
| `decimals` | no | Fixed decimals |
| `dir`, `slo` | yes, unless `informational` | `min` or `max`; the SLO threshold (OBS-003) |
| `amber` | no | Margin beyond the SLO: lower than `slo` for `min`, higher for `max` (OBS-003) |
| `integer` | no | Count SLI: "breached" means at least 1 more than the SLO, because `increase()` is fractional |
| `informational` | no | No SLO; MUST NOT set `dir`, `slo`, `amber` or `alert` (OBS-004) |
| `alert` | no | Alert rule, section 4.1.1 |

#### 4.1.1 Alert Fields

`name`, `for`, `severity` (`info`, `warning` or `critical`), `summary` and `description` are REQUIRED. `window` is the range the SLI is evaluated over in the rule. `min_jobs` (with its REQUIRED `window`) is a quiet-fleet guard, and `min_jobs_where` is a list of matchers (for example `job=agent`) selecting which jobs are counted for it (OBS-006).

### 4.2 Dashboard Definition File (`dashboards.yaml`)

```yaml
dashboards:
  - uid: gh-aw-slo-overview
    title: "gh-aw / SLO Overview"
    description: "Glance: is the fleet meeting expectations right now?"
    tier: glance            # glance | scan | commit
    tags: [slo, glance]
    variables: [slo_window, gh_repo]
    panels:
      - title: Telemetry health
        viz: stat
        slis: [A4]
        at: {x: 0, y: 0}
        w: 24
        h: 3
        link: availability
        question: "Can the numbers below be trusted?"
```

**Dashboard fields**: `uid`, `title`, `description`, `tier`, `variables` and `panels` are REQUIRED. `uid` MUST match `[A-Za-z0-9_-]{1,40}`, because it names the generated file and the Grafana URL. `tags`, `filters` (variables whose `label=~"$variable"` matcher is added to every series), `window` (default window for template calls) and `sections` (titled, optionally collapsed rows after the panels) are OPTIONAL.

**Panel fields**: `viz` is REQUIRED and MUST be one of `stat`, `table`, `timeseries`, `heatmap`, `bargauge`, `piechart` (OBS-008). A panel MUST have `targets` or `slis`. Every generated panel MUST have a `title` and a `question` (OBS-008); both are derived when the panel is derived from SLIs (section 5.3). Other fields: `slis`, `at`, `w`, `h`, `link` (`actions` or a factor key), `targets` (`[{expr, legend}]`), `columns`, `unit`, `decimals`, `min`, `max`, `stack`, `thresholds`, `threshold_base`, `text_mode`, `mappings`, `transformations`, `overrides`, `instant`, `sort` (`{by, desc}`, the column a table is sorted by; applied to `table` panels only and ignored on other viz types), `filters`, `note`, `tier` (`A` or `B`, default `A`).

**Requirements**

- **OBS-001**: A definition file MUST be rejected when it contains a field that this specification does not define.
- **OBS-002**: SLI ids MUST be unique and match one uppercase letter followed by digits. Alert names MUST be unique.
- **OBS-003**: A non-informational SLI MUST define `dir` (`min` or `max`) and a numeric `slo`. When `amber` is defined it MUST lie beyond the SLO: below it for `min`, above it for `max`.
- **OBS-004**: An informational SLI MUST NOT define `dir`, `slo`, `amber` or `alert`.
- **OBS-005**: Every SLI `expr` MUST expand without error at fleet scope and at workflow scope.
- **OBS-006**: An alert's `severity` MUST be one of `info`, `warning`, `critical`, and an alert with `min_jobs` MUST define `window`.
- **OBS-007**: Dashboard `uid` and `title` MUST each be unique across the definition set, `tier` MUST be one of `glance`, `scan`, `commit`, and every factor's `dashboard` MUST be the uid of a defined dashboard.
- **OBS-008**: A panel MUST define `viz` from the allowed set and either `targets` or `slis`, and the generated panel MUST have a title and a question. A panel referencing an unknown SLI, link, filter variable or dashboard variable MUST be rejected.

### 4.3 JSON Schemas

Each definition file has a formal JSON Schema, in the same way as the other gh-aw primitives (workflow frontmatter, MCP configuration, safe outputs):

| File | Schema | Describes |
|------|--------|-----------|
| `slis.yaml` | `slis.schema.json` | Factors, SLIs, SLOs and alert rules (section 4.1) |
| `dashboards.yaml` | `dashboards.schema.json` | Dashboards, panels and sections (section 4.2) |

The schemas are JSON Schema Draft-07 documents, each with a `$id` under `https://github.com/github/gh-aw/schemas/` (`slis.schema.json`, `dashboards.schema.json`) and a `version`. They set `additionalProperties: false` on every object that this specification defines, so an unknown field is rejected (OBS-001), and they declare the types, enumerations (`dir`, `severity`, `tier`, `viz`, variable names), patterns (SLI id) and required fields of sections 4.1 and 4.2. A JSON Schema cannot express every rule, so the schemas are necessary but not sufficient: rules that span fields or files (OBS-002, OBS-003, OBS-005, OBS-007, and the references of OBS-008) are checked by the validator in addition.

The YAML files are validated after parsing, as data. The schemas also let an editor offer completion and inline validation for the files, for example through a `# yaml-language-server: $schema=<path>` comment at the top of a definition file.

- **OBS-044**: The specification MUST ship a JSON Schema for each definition file. Every definition set accepted by a conforming generator MUST validate against these schemas, and the schemas MUST NOT accept a field that section 4 does not define.

---

## 5. Processing Model

The generator reads the definition set and writes one JSON file per dashboard to `dashboards/` and one Prometheus rule file to `alerts/alerts.rules.yml` in the output directory.

### 5.1 Stages

1. **Parse**: both YAML files are parsed as data (any YAML 1.2 parser yields the same data).
2. **Validate**: both files are checked against their JSON Schemas (section 4.3) and the requirements of section 4 are checked. The first error aborts generation with the file, the SLI or panel, and the problem.
3. **Expand**: template calls are expanded (section 5.2).
4. **Build**: panels are derived or taken as written (section 5.3), laid out and rendered as Grafana JSON (section 5.4). Alert rules are rendered (section 7).
5. **Write or check**: files are written, or with `--check` compared with the files already on disk; a difference fails the run (OBS-010).

The `gh aw observability dashboards` command group (section 8) runs stages 1 to 2 for `validate`, 1 to 5 for `build`, and publishes the stage 4 output for `deploy`.

### 5.2 Template Expansion

An `expr` is PromQL text with `{{function arg ...}}` calls. Calls nest. Arguments are whitespace-separated and are a label matcher or option (`key=value`, `key!=value`), a nested call, or a quoted PromQL fragment (`"{{jobs window=7d}} / 7"`).

**Names.** Label names usable in matchers are `workflow`, `job`, `engine`, `model`, `result`, `tool_status`, `output_type`, `error_type`, `token_type` and `le`; each maps to a Prometheus label (Appendix A.2). Metric keys are the keys of Appendix A.1.

**Shared options** of the series functions: `window=W` (a range such as `6h`, `$slo_window` or `$__range`), `by=a,b` (group by these labels; `by=none` forces one value) and `fn=rate` (use `rate()` over `$__rate_interval` instead of `increase()`).

**Function vocabulary.** Unknown functions MUST fail generation (OBS-009).

| Function | Expands to |
|----------|------------|
| `{{series KEY [_suffix] [matchers] [options]}}` | A summed counter delta or rate for the metric `KEY`; `_suffix` selects `_count`, `_bucket` or `_sum` of a histogram |
| `{{jobs [matchers] [options]}}` | Job completions (`gh_aw_job_duration_seconds_count`) |
| `{{outputs [type=T] [options]}}` | Safe-output items; `type` is the safe-output type |
| `{{tool_calls [status=ok] [options]}}` | Tool calls; `status` is `ok` or `error` |
| `{{tokens type=T [options]}}` | Tokens of one type: `input`, `output`, `cache_read`, `cache_write` |
| `{{total_tokens [window=W] [by=...]}}` | `input + output + cache_write` (OBS-012) |
| `{{non_cache_input [fn=rate] [window=W]}}` | `input - cache_read`, floored at 0 |
| `{{cost [fn=rate] [window=W]}}` | Estimated USD from the `$price_*` variables (per 1M tokens); per hour with `fn=rate` |
| `{{quantile PHI [metric=M] [fn=rate] [window=W] [by=...] [matchers]}}` | `histogram_quantile` over a histogram (`jobDuration` by default, also `agentDuration`, `agentTurns`) |
| `{{active_workflows window=W}}` | Number of workflows with at least one job in the window |
| `{{otlp_failures [default_window=W]}}` | OTLP export failures (never workflow-scoped) |
| `{{ratio NUM DEN}}` | `NUM / DEN` (OBS-011) |
| `{{ratio_strict NUM DEN}}` | `NUM / DEN` with no value when `DEN` is 0 or `NUM` is absent; for Tier B numerators (OBS-043) |
| `{{or_zero EXPR}}` | `EXPR or vector(0)` at fleet scope, so "series absent" counts as 0 events |
| `{{round EXPR}}` | `round(EXPR)` |
| `{{per_hour EXPR}}` | `EXPR * 3600`, for per-second rates |

Examples:

```yaml
expr: "{{ratio {{jobs result=timed_out}} {{jobs result!=cancelled}}}}"           # A2
expr: "{{ratio {{total_tokens window=1d}} \"{{total_tokens window=7d}} / 7\"}}"  # C2
expr: "{{quantile 0.95 job=agent}}"                                              # R1
```

The **caller** supplies the scope; the template does not. At fleet scope no filter is added and the result is one value. At workflow scope the dashboard's `filters` (for example `$workflow`) are added and the result is grouped by workflow. The same SLI template therefore serves the glance tier and the scan tier.

The window of a call is, in order of precedence: the call's `window=`, the scope's window (an alert's `window`, or the dashboard's `window`), then `$slo_window`.

**Requirements**

- **OBS-009**: An unknown template function, label name, metric key or option MUST fail generation. Text outside `{{ }}` MUST be copied unchanged.
- **OBS-011**: `ratio NUM DEN` MUST expand so that the result has no value when `DEN` is 0 and is 0 when `NUM` is absent and `DEN` is positive.
- **OBS-012**: `total_tokens` MUST equal input plus output plus cache-write tokens, and MUST NOT add cache-read tokens, because the `input` token type already includes cache reads (gh-aw `model_costs.cjs`). A missing cache-write series MUST count as 0.
- **OBS-013**: The token type values used in queries MUST equal the values the gh-aw emitter writes (`input`, `output`, `input_cache_read`, `input_cache_write`).
- **OBS-014**: Fleet-scope expansions MUST NOT contain `$workflow` or any other dashboard filter.
- **OBS-043**: A ratio whose numerator is a Tier B metric MUST use `ratio_strict NUM DEN`, which has no value when `NUM` is absent or `DEN` is 0, so a metric that is not emitted yet is never shown as a healthy 0.

### 5.3 Panel Derivation

A panel with `slis` and no `targets` is derived:

- `stat` with one SLI: the fleet-scope value, titled with the factor label, coloured by the SLI's threshold steps (section 5.5), linking to the factor's scan dashboard.
- `table` with SLIs of one factor: one row per workflow, one column per SLI plus a "Jobs in window" column, SLI cells coloured by SLO, sorted worst first, the workflow cell linking to the commit dashboard.
- `timeseries`: the first SLI at workflow scope over time, with the SLO as a dashed red line and the amber margin as a dashed orange line.

A panel with `targets` is rendered as written after template expansion.

### 5.4 Rendering

Panels flow left to right and wrap at a grid width of 24, unless `at` places them. Every panel gets a description assembled from its question, its metric tier and its SLI ids (OBS-020). Every query uses the `${ds}` data source variable (OBS-022). Dashboard JSON uses Grafana schema version 39. Output MUST be deterministic: the same definitions MUST yield byte-identical files (OBS-010).

### 5.5 Threshold Steps

For a `min` SLI the base colour is red, with an orange step at `amber` (when defined) and a green step at `slo`. For a `max` SLI the base colour is green, with an orange step just above `slo` and, when `amber` is defined, a red step just above `amber`. Without `amber` the step just above `slo` is red.

- **OBS-010**: Regenerating from the same definitions MUST reproduce the files on disk, and the generator MUST offer a check mode that fails when they differ.
- **OBS-015**: A value exactly equal to the SLO MUST count as met. For a ceiling, the first breach step MUST be the smallest representable amount above the SLO (one more for `integer` SLIs).

---

## 6. Dashboard Specification

### 6.1 Tiers

| Tier | Dashboard (uid) | Question |
|------|-----------------|----------|
| Glance | `gh-aw-slo-overview` | Is the fleet meeting expectations right now, and which factor is not? |
| Scan | `gh-aw-slo-availability`, `-responsiveness`, `-throughput`, `-quality`, `-cost` | Which workflows violate this SLO, and since when? |
| Commit | `gh-aw-workflow-drilldown` | Which job or model is behind this workflow's SLO violation? |

### 6.2 Happiness Factors, SLIs and SLOs

SLOs below are the initial defaults in `slis.yaml`. The SLO definition includes the measurement parameters:

- **Observation window**: `$slo_window` (default `7d`). An SLO statement is true for the last 7 days of data. If an SLI drops below its SLO and then recovers, the SLO remains breached until the full window contains only healthy data. SLIs with fixed windows (A1 Fleet liveness = 6h, A4 Telemetry health = 1h) use their own window regardless of `$slo_window`.
- **Measurement frequency**: SLI values are recalculated on every dashboard refresh or alert evaluation cycle. The underlying Prometheus scrape interval is typically 15s–60s; `$__rate_interval` adjusts rate calculations automatically.
- **What is measured**: gh-aw runtime telemetry exported via OTLP — job outcomes, durations, tool calls, token usage, safe outputs. Process-level outcomes (PRs merged, issues closed, deployment frequency) are out of scope; those belong to DORA/SPACE metrics.
- **Aggregation method**: every ratio and quantile SLI is computed as a single aggregate over all runs in the window — not as an average of per-workflow values. For example, Q1 (Job success ratio) is `sum(successful jobs across all workflows) / sum(non-cancelled jobs across all workflows)`, not `mean(success ratio of workflow A, success ratio of workflow B, …)`. This avoids Simpson's paradox (the "hospital temperature" problem), where a fleet-wide average of per-workflow ratios can look healthy even when the fleet is not, because low-volume workflows with extreme values skew the mean. Per-workflow breakdowns are shown on the Scan tier, where each workflow's ratio is computed from its own numerator and denominator.

| Factor | SLI | Definition | SLO | Amber |
|--------|-----|------------|-----|-------|
| Availability | A1 Fleet liveness | jobs reported in the last 6h | >= 1 | n/a |
| | A2 Timeout ratio | `timed_out` jobs / jobs with a non-empty, non-cancelled result | <= 2% | <= 4% |
| | A3 Silent workflows | active in 7d, silent in 24h | informational | n/a |
| | A4 Telemetry health | OTLP export failures in 1h (trust gate) | 0 | n/a |
| Responsiveness | R1 Agent job p95 | p95 of `agent` job duration | <= 20 min | <= 25 min |
| | R2 Agent job p50 | median | informational | n/a |
| Throughput | T1 Throughput vs baseline | successful agent runs, 24h / 7d daily average | >= 60% | >= 40% |
| | T2 Productive outputs per run | non-`noop` safe outputs / agent runs | >= 0.5 | >= 0.3 |
| Quality | Q1 Job success ratio | successful / jobs with a non-empty, non-cancelled result | >= 95% | >= 90% |
| | Q2 Tool call success ratio | `ok` / all tool calls | >= 90% | >= 80% |
| | Q3 Incomplete-run rate | `report_incomplete` outputs / agent runs | <= 5% | <= 10% |
| Cost efficiency | C1 Tokens per output vs baseline | 7d tokens per output / 28d | <= 1.5x | <= 2x |
| | C2 Burn rate vs baseline | 24h tokens / 7d daily average | <= 2x | <= 3x |
| | C3 Cache hit ratio | cache-read / input tokens | >= 40% | >= 20% |
| | C4 Credit and rate-limit events | limit-exceeded + rate-limit errors | 0 | n/a |

**Minimum-volume guards.** T1 and T2 append an `and (count >= N)` guard to their expressions. When the guard is not met the panel shows "No data" rather than a potentially misleading 0%. This prevents event-driven or low-volume workflows from appearing red when they simply had no runs in the numerator window. T1 requires at least 7 successful agent runs in 7 days (averaging >= 1/day); T2 requires at least 5 agent jobs in the SLO window. The guard does not change the SLO; it suppresses display when the sample size is too small to be meaningful.

- **OBS-046**: When an SLI expression includes a minimum-volume guard, the guard MUST use the denominator count of the same expression, and the panel MUST show "No data" (not zero) when the guard is not met.

### 6.3 Glance Dashboard

The glance dashboard is fleet level, ignores `$workflow`, and fits one screen: a telemetry-health banner (A4, the trust gate) on row 0 and one `stat` panel per happiness factor on the row below. Each factor stat shows the factor's primary SLI (A2, R1, T1, Q1, C2) against its SLO, with the SLI name and SLO in the legend. Because only the primary SLI is shown, a green glance means the primary SLIs are met, not that every SLI of the factor is; the remaining SLIs are on the scan dashboard.

- **OBS-016**: The glance dashboard MUST contain the telemetry-health banner (A4) and exactly one stat per happiness factor, and the stat row MUST be below the banner.
- **OBS-017**: Each glance stat MUST link to the scan dashboard of its factor.
- **OBS-031**: The telemetry-health banner MUST be the first panel (row 0) and MUST state in text when exports are failing.

### 6.4 Scan Dashboards

Each factor has one scan dashboard with the `$workflow` filter, `$slo_window` and `$gh_repo`. It contains a per-workflow table of the factor's SLIs sorted worst first, with a sample-size column, an SLI-versus-SLO time series per SLI, and a distribution or breakdown panel where one fits (duration heatmap, token mix, failure causes).

- **OBS-018**: Each scan dashboard MUST contain a per-workflow table sorted worst first whose workflow column links to the commit dashboard, and at least one time series that draws the SLO as a dashed line.
- **OBS-019**: Every SLI MUST appear on the scan dashboard of its own factor, and no scan panel MAY trace to an SLI of another factor.

### 6.5 Commit Dashboard

`gh-aw-workflow-drilldown` has the variables `$workflow`, `$job`, `$model`, `$result` and `$gh_repo`. It shows duration by result, jobs and errors by job, agent failures by `error_type` and model, tool calls by status, turns, tokens by type and model, safe-output types and estimated cost. Tier B panels sit in a collapsed row. Metrics carry no run identifier, so root cause for a single run is one click away: a link to the workflow's GitHub Actions run list.

- **OBS-023**: The commit dashboard MUST define the `workflow`, `job`, `model` and `gh_repo` variables and MUST link to GitHub Actions using `$gh_repo`.

### 6.6 Panel and Query Requirements

- **OBS-020**: Every panel MUST have a description that states the question it answers, its metric tier and the SLI ids it traces to, a unit, and `noValue` of `No data`. Stat, table, bar gauge and pie panels MUST NOT map null to zero.
- **OBS-021**: Queries MUST use only metric names from Appendix A.1 and MUST NOT use alias or compatibility series (Appendix A.3; summing them double-counts). A Tier B metric MUST appear only in a collapsed Tier B row.
- **OBS-022**: Every query MUST use the `${ds}` data source variable. Every `$variable` used in a query MUST be a variable of the dashboard. Top-level panels MUST NOT overlap and MUST fit the 24-column grid.

Every dashboard MUST carry the `gh-aw` tag and a dashboards link that lists dashboards with that tag, so the seven dashboards navigate by uid.

---

## 7. Alert Rules

One Prometheus alert rule is generated for each SLI that defines `alert`. The rule's expression is the SLI at fleet scope, evaluated over the alert's `window`, compared with the SLO. Rule labels carry `severity` and `sli`; annotations carry `summary` and a `description` that ends with the SLO text.

| Alert | SLI | Window | For |
|-------|-----|--------|-----|
| `GhAwFleetSilent` | A1 | 6h | 0m |
| `GhAwTimedOutJobs` | A2 | 6h | 15m |
| `GhAwTelemetryBroken` | A4 | 15m | 15m |
| `GhAwSlowAgentJobs` | R1 | 6h | 30m |
| `GhAwHighFailureRate` | Q1 | 1h | 15m |
| `GhAwHighIncompleteRate` | Q3 | 6h | 30m |
| `GhAwTokenBurnSpike` | C2 | 1d vs 7d | 1h |

- **OBS-024**: There MUST be exactly one rule per SLI alert definition. The rule MUST compare the SLI with its SLO (`<` for `min`, `>` for `max`) and MUST NOT contain dashboard variables.
- **OBS-025**: A rule with `min_jobs` MUST include a guard that suppresses the alert when fewer than that many jobs (as selected by `min_jobs_where`) ran in the alert's window.
- **OBS-026**: Rules MUST NOT use Tier B metrics.

---

## 8. Command Line Interface

This section defines `gh aw observability`, a command group of the `gh aw` extension, and its `dashboards` subcommand group. `dashboards` runs the processing model (section 5) and publishes its output. It is a core deliverable of this proposal. It is **experimental** (section 8.1).

Observability is broader than dashboards: logs, traces and alerting pipelines are likely future topics. The command is therefore scoped by topic. `gh aw observability` owns no behaviour of its own; each topic is a subcommand group, so a new topic such as `gh aw observability logs` or `gh aw observability traces` can be added without changing any existing command.

```
gh aw observability dashboards build [flags]    Build dashboards and alert rules from definitions
gh aw observability dashboards extract [flags]  Turn Grafana dashboard JSON back into definitions
gh aw observability dashboards validate [flags]    Check definitions without writing anything
gh aw observability dashboards deploy   [flags]    Push generated dashboards to a Grafana instance
```

### 8.1 Command Group and Experimental Status

`observability` is registered in the `analysis` command group next to `logs`, `audit` and `health`, and `dashboards` is its only subcommand group in this version. The dashboard subcommands do not require a compiled workflow, a repository checkout or GitHub authentication; only `deploy` needs network access (section 8.4).

While experimental, flags, output formats, exit codes and the definition schema MAY change in any release without a deprecation period, and the command MUST NOT be relied on in automation without pinning the `gh aw` version. The marker is removed by a change to this specification that moves it out of Working Draft status.

- **OBS-032**: The `observability` group, the `dashboards` group and each subcommand MUST be marked experimental: the short help of each MUST begin with `Experimental:`, and every invocation MUST print a one-line experimental notice to standard error. The notice MUST NOT be written to standard output, so that output remains machine readable.
- **OBS-033**: The `dashboards` group MUST provide exactly the subcommands `build`, `extract`, `validate` and `deploy`, and the `observability` group MUST NOT define any of them directly. Every dashboards subcommand MUST accept `--definitions <dir>` (default: the definition set embedded in the extension) and MUST exit with 0 on success, 1 on a validation, build or deploy failure, and 2 on a usage error.

### 8.2 `build`

```
gh aw observability dashboards build [--definitions <dir>] [--output <dir>] [--check]
gh aw observability dashboards build --init-definitions <dir> [--force]
```

| Flag | Default | Meaning |
|------|---------|---------|
| `--definitions <dir>` | embedded set | Directory containing `slis.yaml` and `dashboards.yaml` |
| `--output <dir>` | `./observability/grafana` | Directory to write `dashboards/*.json` and `alerts/alerts.rules.yml` into (created if absent) |
| `--check` | off | Write nothing; compare the generated files with those in `--output` and exit 1 if any differ, are missing or are unexpected (a `dashboards/*.json` file with no matching dashboard uid) |
| `--init-definitions <dir>` | none | Write the embedded `slis.yaml` and `dashboards.yaml` into `<dir>` as a starting point for customisation, then exit |
| `--force` | off | With `--init-definitions`, overwrite existing files |

Output is the seven dashboards and the alert rule file of sections 6 and 7 for the default definition set. A customised definition set yields the dashboards and rules it defines.

- **OBS-034**: For the embedded definition set, the output MUST equal golden files committed in the `gh-aw` repository (`observability/grafana/`), and continuous integration MUST fail when `build --check` reports a difference.
- **OBS-035**: `build` MUST validate before writing and MUST write nothing when validation fails. It MUST write only the files it generates and MUST NOT delete other files. With `--check` it MUST NOT write or modify any file.
- **OBS-036**: `--init-definitions` MUST NOT overwrite an existing file unless `--force` is given, and MUST write only `slis.yaml` and `dashboards.yaml`.

### 8.2.1 `extract`

```
gh aw observability dashboards extract --from <dir|file> [--output <dir>] [--definitions <dir>] [--force]
```

`extract` is the reverse of `build`: it turns Grafana dashboard JSON back into `slis.yaml` and `dashboards.yaml`, so that a dashboard edited in the Grafana UI and exported as JSON is captured in source control.

| Flag | Default | Meaning |
|------|---------|---------|
| `--from <dir\|file>` | required | One dashboard JSON file, or a directory of `*.json` files (the `dashboards/` directory `build` writes, or a directory that holds one) |
| `--output <dir>` | `./observability/grafana/definitions` | Directory to write `slis.yaml` and `dashboards.yaml` into (created if absent) |
| `--definitions <dir>` | embedded set | Base definitions: the source of `slis.yaml` and of the dashboards that are not extracted |
| `--force` | off | Overwrite existing files in `--output` |

`extract` is a lossy direction and is experimental within an experimental command. It MUST state its limits in its help text. In this version:

- PromQL is written as literal `targets`; template calls and SLI derivation are not recovered. Panel structure (`viz`, grid position, unit, decimals, min, max, thresholds, mappings, transformations, overrides, links, table sort), dashboard variables, tags, rows and SLI references (from the panel description) are recovered.
- `slis.yaml` is copied from the base definitions, because SLI queries, SLOs and alerts cannot be recovered from dashboards. An extracted dashboard replaces the base dashboard with the same `uid`; base dashboards that were not extracted are kept.
- What the definition format cannot express is dropped with a warning on standard error: panel types outside the `viz` set, panels without queries, variables that are not in the variable list, and dashboard settings that `build` fixes (time range, refresh, dashboard links). Panel ids are renumbered.
- A dashboard MUST have at least one panel before its first row; a dashboard that starts with a row is rejected with an error (exit 1), because the definition format needs a leading panel list. The dashboard tier is taken from a tier tag, else from the `uid`: `gh-aw-slo-overview` is `glance`, `gh-aw-workflow-drilldown` is `commit`, and any other uid is `scan`.

- **OBS-045**: `extract` MUST write nothing unless the extracted definitions pass the same validation as `validate`, MUST NOT overwrite `slis.yaml` or `dashboards.yaml` in `--output` unless `--force` is given, and MUST write only those two files. For the dashboards that `build` writes from the embedded definitions, `build` followed by `extract` and `build` again MUST give identical JSON. Where `build` would not reproduce an extracted dashboard, `extract` MUST warn on standard error.

### 8.3 `validate`

```
gh aw observability dashboards validate [--definitions <dir>] [--json]
```

`validate` runs the parse and validate stages (section 5.1), including validation against the JSON Schemas of section 4.3 and template expansion of every SLI at fleet and workflow scope (OBS-005), and writes nothing. On success it prints a one-line summary (SLI, dashboard and panel counts). On failure each error is one line of the form `<file>: <sli-or-panel>: <problem>`; with `--json` the errors are a JSON array of `{file, path, message}` on standard output.

- **OBS-037**: `validate` MUST perform no file writes and no network access, MUST report the first error and SHOULD report every error found, and MUST exit 1 when a definition file does not validate against its schema (OBS-044) or any requirement of section 4 or OBS-005, OBS-009 is violated.

### 8.4 `deploy`

```
GRAFANA_TOKEN=<service-account-token> \
gh aw observability dashboards deploy --url <grafana-url> --datasource-uid <uid> \
  [--datasource-type <type>] [--folder <title>] [--definitions <dir>] [--from <dir>] \
  [--dry-run] [--verify] [--allow-insecure-http]
```

| Flag / variable | Default | Meaning |
|-----------------|---------|---------|
| `--url <url>` | `GRAFANA_URL` | Grafana base URL |
| `GRAFANA_TOKEN` | required | Service account token with dashboard and folder write permission. Environment only |
| `--datasource-uid <uid>` | `PROM_DS_UID` | UID of the Prometheus data source; becomes the current value of the `ds` variable of every dashboard |
| `--datasource-type <type>` | `GRAFANA_DS_TYPE` or `prometheus` | Datasource type string. Set to `grafana-azureprometheus-datasource` for Azure Managed Grafana. When the type differs from `prometheus`, the command patches every datasource reference and variable filter query in each dashboard to match |
| `--folder <title>` | `gh-aw` | Folder to deploy into; created if absent |
| `--from <dir>` | none | Deploy the `dashboards/*.json` files already in `<dir>` instead of building |
| `--dry-run` | off | Print each dashboard uid, title and target folder; make no network request |
| `--verify` | off | After deploy, run the queries of every panel and variable (section 8.5) |
| `--allow-insecure-http` | off | Permit a non-loopback `http://` URL |

Behaviour: validate and build (or read `--from`) in memory; ensure the folder exists; for each dashboard send `POST /api/dashboards/db` with `overwrite: true` and the folder UID; print the resulting dashboard URL. Alert rules are not deployed, because Prometheus rule files are not managed through the Grafana dashboard API; operators load `alerts/alerts.rules.yml` into Prometheus or their ruler.

- **OBS-038**: The Grafana token MUST be read from the `GRAFANA_TOKEN` environment variable only. There MUST be no flag, definition field or file for it, and the token and the `Authorization` header MUST NOT appear in any output, log or error message.
- **OBS-039**: `deploy` MUST be idempotent: dashboards are identified by `uid` and overwritten, the folder is reused when present, and a second run with the same inputs MUST leave Grafana unchanged. `deploy` MUST NOT create, modify or delete anything other than the target folder and the dashboards it deploys.
- **OBS-040**: `deploy` MUST validate and build (or parse `--from` files as JSON dashboards) before the first network request, and MUST make no request when that fails. `--dry-run` MUST make no network request.
- **OBS-041**: `deploy` MUST contact only the host of `--url`, MUST apply a request timeout, and MUST refuse a non-loopback `http://` URL unless `--allow-insecure-http` is given. It MUST attempt every dashboard even if an earlier one fails, report one result line per dashboard, and exit 1 if any dashboard failed.

### 8.5 `deploy --verify`

With `--verify` the command runs each panel and variable query through Grafana's `/api/ds/query` as an instant query over the last 7 days, with dashboard variables substituted (`$__range`, `$slo_window` as `7d`, `$__rate_interval` as `5m`, `$price_*` as `0`, filter variables as `.*`), and prints `OK`, `NO DATA` or `ERROR` per query. `NO DATA` is expected for Tier B panels and for a fleet that has not yet produced the data. It then checks that each metric name of Appendix A.1 exists in the data source.

- **OBS-042**: `--verify` SHOULD be supported. When supported it MUST exit 1 if any query returns `ERROR`, MUST NOT treat `NO DATA` as an error, and MUST NOT write anything to Grafana beyond what `deploy` already did.

### 8.6 Proposed Repository Layout in `github/gh-aw`

| Path | Content |
|------|---------|
| `pkg/cli/observability_command.go` | Cobra `observability` command group and its `dashboards` subcommand group with `build`, `extract`, `validate` and `deploy` |
| `pkg/cli/observability/` | Go packages: YAML loading and validation (section 4), template expansion (section 5.2), panel derivation and rendering (sections 5.3 to 5.5), alert rendering (section 7), Grafana client (section 8.4) |
| `observability/grafana/definitions/` | `slis.yaml` and `dashboards.yaml`; the default definition set, embedded with `go:embed` by `observability/grafana/embed.go` |
| `observability/grafana/schemas/slis.schema.json`, `observability/grafana/schemas/dashboards.schema.json` | The JSON Schemas of section 4.3, published for editors and other tools and embedded by the same `embed.go`, so the embedded and published copies cannot differ; compiled for `validate` |
| `observability/grafana/dashboards/`, `observability/grafana/alerts/` | Golden generated output (OBS-034), importable by hand without the CLI |
| `observability/grafana/README.md` | Operator guide: collector prerequisites (section 9.3), deploy, variables |
| `docs/src/content/docs/reference/observability-grafana.md` | Reference documentation for the command |
| `specs/grafana-dashboards-spec.md` | This specification |

The extension has no Node.js dependency: the processing model is implemented in Go, using a standard YAML library.

---

## 9. Security Considerations

### 9.1 Definitions Are Data

The generator MUST treat both YAML files as data. It MUST NOT evaluate, `eval` or import code from them, and it MUST NOT perform network access. Template functions are a fixed vocabulary implemented by the generator; a definition cannot add one. This keeps a contributed definition file reviewable as configuration rather than as a program. `build`, `validate` and `deploy --dry-run` perform no network access.

- **OBS-027**: The generator MUST NOT execute code from definition files and MUST NOT access the network. Of the command's subcommands only `deploy` MAY access the network, and only as OBS-041 allows.

### 9.2 Credentials

Generated dashboards and alert rules MUST NOT embed credentials, tokens or hostnames. The Grafana URL and token are supplied at run time (section 8.4) and MUST NOT be written to any generated file.

- **OBS-028**: Generated artefacts MUST NOT contain credentials.

### 9.3 Collector Prerequisites and Synthetic Data

gh-aw emits delta temporality. A delta-to-cumulative step is REQUIRED before the Prometheus exporter, otherwise `rate()` and `increase()` return wrong values. A working OpenTelemetry Collector pipeline:

```yaml
receivers:
  otlp:
    protocols:
      grpc: { endpoint: 0.0.0.0:4317 }
      http: { endpoint: 0.0.0.0:4318 }
processors:
  delta_to_cumulative:      # some collector builds name it `deltatocumulative`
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

Prometheus MUST scrape the exporter. Metric names are as in Appendix A; a collector that maps names differently requires the name map (Appendix A) to be adjusted. Any tool that produces synthetic metric data for trying the dashboards MUST label its output as synthetic.

- **OBS-029**: Synthetic metric output MUST be labelled as synthetic.

### 9.4 Threshold Tuning

SLO thresholds in this version are defaults chosen without a measured baseline.

- **OBS-030**: Operators SHOULD tune absolute SLO thresholds after a week of real data. Relative SLOs (T1, C1, C2) compare the fleet with its own trailing baseline for that reason.

---

## 10. Compliance Testing

Tests for the generator requirements (OBS-001 to OBS-031, OBS-043 and OBS-044) and for the command requirements (OBS-032 to OBS-042 and OBS-045) are implemented as Go tests in `pkg/cli/observability/` (`definitions_test.go`, `build_test.go`, `commands_test.go`, `extract_test.go`, `spec_test.go`). A traceability test fails if a requirement is missing from the checklist, or if a listed test no longer exists.

### 10.1 Test Requirements

| Test ID | Requirement(s) | Verifies | Test title contains |
|---------|----------------|----------|---------------------|
| T-OBS-001 | OBS-001 | Unknown fields are rejected in both files | `rejects unknown fields` |
| T-OBS-002 | OBS-002 | SLI ids and alert names are unique | `ids and alert names are unique` |
| T-OBS-003 | OBS-003 | Direction, SLO and amber placement are validated | `every SLI has a factor, query, and a coherent SLO` |
| T-OBS-004 | OBS-004 | Informational SLIs cannot carry an SLO or alert | `Informational cannot carry an SLO or alert` |
| T-OBS-005 | OBS-005 | Every SLI expands at both scopes with no template left over | `leaves no unexpanded template` |
| T-OBS-006 | OBS-006 | Alert severity and `min_jobs` window are validated | `alert rules need a window` |
| T-OBS-007 | OBS-007 | Unique uid and title; every factor has a scan dashboard | `every factor must have its scan dashboard` |
| T-OBS-008 | OBS-008 | Panel viz, targets or SLIs, question and title; unknown references rejected | `a panel needs targets or SLIs` |
| T-OBS-009 | OBS-009 | Unknown template function, label, metric key rejected | `errors name the problem` |
| T-OBS-010 | OBS-010 | Committed JSON and alerts are fresh and deterministic | `committed dashboard JSON is fresh` |
| T-OBS-011 | OBS-011 | Ratio shows no data for a zero denominator | `ratio shows no data` |
| T-OBS-012 | OBS-012 | Total tokens add cache writes, not cache reads | `total_tokens adds cache writes` |
| T-OBS-013 | OBS-013 | Token types match the emitter | `Token type filters match emitter` |
| T-OBS-026 | OBS-043 | Tier B ratios show no data while the metric is absent | `tier B ratio panels show no data` |
| T-OBS-027 | OBS-044 | Definition files validate against the JSON Schemas, and the schemas reject unknown or malformed fields | `schemas validate the definition files` |
| T-OBS-014 | OBS-014 | Fleet queries have no `$workflow` | `fleet queries carry no $workflow filter` |
| T-OBS-015 | OBS-015 | Threshold steps put the SLO on the met side | `threshold steps colour the right side of the SLO` |
| T-OBS-016 | OBS-016, OBS-017, OBS-031 | Glance banner and one stat per factor, linking to scan | `glance: telemetry banner plus five factor stat panels` |
| T-OBS-018 | OBS-018 | Scan table sorted worst first, drilldown link, SLO line | `Scan every panel traces to SLIs of its own factor` |
| T-OBS-019 | OBS-019 | Every SLI is on its factor's scan dashboard | `is shown on a scan dashboard` |
| T-OBS-020 | OBS-020 | Panel descriptions, units, `noValue`, no null-to-zero | `Every dashboard panels are well formed` |
| T-OBS-021 | OBS-021 | Metric names from the map, no aliases, Tier B only in its row | `Every dashboard panels are well formed` |
| T-OBS-022 | OBS-022 | Data source variable, defined variables, no overlap | `Every dashboard panels are well formed` |
| T-OBS-023 | OBS-023 | Commit dashboard variables and Actions link | `commit: drilldown has workflow/job/model variables` |
| T-OBS-024 | OBS-024, OBS-026 | One rule per SLI alert, thresholds from the table, no Tier B | `alerts: one rule per SLI alert` |
| T-OBS-025 | OBS-025 | Minimum-job guard on ratio and quantile alerts | `require a minimum job count` |
| T-OBS-028 | OBS-032 | Every invocation prints the experimental notice on standard error only | `Command prints the experimental notice` |
| T-OBS-029 | OBS-032 | The group and every subcommand help begin with `Experimental:` | `Command help begins with Experimental` |
| T-OBS-030 | OBS-033 | `dashboards` provides exactly `build`, `extract`, `validate` and `deploy`, and `observability` defines none directly | `Command dashboards provides exactly build` |
| T-OBS-031 | OBS-033 | Exit codes 0, 1 and 2, and `--definitions` on every subcommand | `Build exit codes are zero on success` |
| T-OBS-032 | OBS-034 | Generated output equals the committed golden files and `--check` agrees | `build output equals the committed golden files` |
| T-OBS-033 | OBS-035 | `build` validates before writing and writes nothing on failure | `build validates before writing` |
| T-OBS-034 | OBS-035 | `build` writes only its files, deletes nothing, and `--check` writes nothing | `build writes only its own files` |
| T-OBS-035 | OBS-036 | `--init-definitions` writes two files and never overwrites without `--force` | `--init-definitions writes only` |
| T-OBS-036 | OBS-037 | `validate` is read-only and reports schema and cross-field errors | `validate is read-only` |
| T-OBS-037 | OBS-038 | The token comes from the environment only and is never printed | `GRAFANA_TOKEN from the environment only` |
| T-OBS-038 | OBS-039 | `deploy` is idempotent and writes only the folder and dashboards | `is idempotent` |
| T-OBS-039 | OBS-040 | `deploy` validates before the first request; `--dry-run` makes none | `deploy validates and builds before the first request` |
| T-OBS-040 | OBS-041 | `deploy` contacts only the `--url` host, refuses plain http, attempts every dashboard | `deploy contacts only the --url host` |
| T-OBS-041 | OBS-041 | `deploy` applies a request timeout | `deploy applies a request timeout` |
| T-OBS-042 | OBS-042 | `--verify` exits 1 on `ERROR` and not on `NO DATA` | `Deploy verify exits one on a query error` |
| T-OBS-043 | OBS-045 | `build`, `extract`, `build` gives identical JSON for the committed dashboards | `Extract then build reproduces the committed dashboards exactly` |
| T-OBS-044 | OBS-045 | `extract` refuses to overwrite without `--force`, writes nothing on failure, and warns about what it cannot express | `Extract refuses to overwrite without force` |
| T-OBS-045 | OBS-045 | `extract` captures a UI edit, keeps unextracted base dashboards, and reports what `build` does not reproduce | `Extract captures an edit made in the Grafana UI` |

OBS-027 to OBS-030 are verified by review: the generator imports no network or `eval` facility, and the artefacts are inspected for credentials. OBS-030 is a SHOULD and is operator practice. OBS-032 to OBS-042 and OBS-045 apply to the command: command tests run it in-process against a temporary directory, and `deploy` tests run against a local HTTP test server that stands in for Grafana (no real Grafana is required). The Go command is tested the same way.

### 10.2 Compliance Checklist

| Requirement | Test ID(s) | Level | Status |
|-------------|-----------|-------|--------|
| OBS-001 Unknown fields rejected | T-OBS-001 | 1 | Required |
| OBS-002 Unique ids | T-OBS-002 | 1 | Required |
| OBS-003 SLO and amber valid | T-OBS-003 | 1 | Required |
| OBS-004 Informational has no SLO | T-OBS-004 | 1 | Required |
| OBS-005 Expressions expand at both scopes | T-OBS-005 | 1 | Required |
| OBS-006 Alert fields valid | T-OBS-006 | 1 | Required |
| OBS-007 Dashboard identity and factor coverage | T-OBS-007 | 1 | Required |
| OBS-008 Panel validity | T-OBS-008 | 1 | Required |
| OBS-009 Template errors fail generation | T-OBS-009 | 1 | Required |
| OBS-010 Deterministic, checkable output | T-OBS-010 | 1 | Required |
| OBS-011 Ratio semantics | T-OBS-011 | 1 | Required |
| OBS-012 Token total contract | T-OBS-012 | 1 | Required |
| OBS-013 Token types match emitter | T-OBS-013 | 1 | Required |
| OBS-014 Fleet scope has no filter | T-OBS-014 | 1 | Required |
| OBS-015 SLO value counts as met | T-OBS-015 | 1 | Required |
| OBS-016 Glance structure | T-OBS-016 | 1 | Required |
| OBS-017 Glance links to scan | T-OBS-016 | 1 | Required |
| OBS-018 Scan structure | T-OBS-018 | 1 | Required |
| OBS-019 SLI coverage on scan | T-OBS-019 | 1 | Required |
| OBS-020 Panel descriptions and units | T-OBS-020 | 1 | Required |
| OBS-021 Metric names | T-OBS-021 | 1 | Required |
| OBS-022 Variables and layout | T-OBS-022 | 1 | Required |
| OBS-023 Commit dashboard | T-OBS-023 | 1 | Required |
| OBS-024 One rule per alert | T-OBS-024 | 1 | Required |
| OBS-025 Quiet-fleet guard | T-OBS-025 | 1 | Required |
| OBS-026 No Tier B alerts | T-OBS-024 | 1 | Required |
| OBS-027 Definitions are data | Review | 1 | Required |
| OBS-028 No credentials in artefacts | Review | 1 | Required |
| OBS-029 Synthetic data labelled | Review | 1 | Required |
| OBS-030 Tune thresholds | Operator practice | 2 | Recommended |
| OBS-031 Telemetry banner first | T-OBS-016 | 1 | Required |
| OBS-032 Experimental marking | T-OBS-028, T-OBS-029 | 1 | Required |
| OBS-033 Subcommands, flags and exit codes | T-OBS-030, T-OBS-031 | 1 | Required |
| OBS-034 Golden files and CI check | T-OBS-032 | 1 | Required |
| OBS-035 Build validates first, writes only its files | T-OBS-033, T-OBS-034 | 1 | Required |
| OBS-036 Init-definitions does not overwrite | T-OBS-035 | 1 | Required |
| OBS-037 Validate is read-only and offline | T-OBS-036 | 1 | Required |
| OBS-038 Token from environment only | T-OBS-037 | 1 | Required |
| OBS-039 Import is idempotent and scoped | T-OBS-038 | 1 | Required |
| OBS-040 Import validates before any request | T-OBS-039 | 1 | Required |
| OBS-041 Import host, timeout, TLS and per-dashboard results | T-OBS-040, T-OBS-041 | 1 | Required |
| OBS-042 Verify semantics | T-OBS-042 | 2 | Recommended |
| OBS-043 Tier B ratios have no zero-fill | T-OBS-026 | 1 | Required |
| OBS-044 JSON Schemas for definition files | T-OBS-027 | 1 | Required |
| OBS-045 Extract is validated, never clobbers, and round-trips | T-OBS-043, T-OBS-044, T-OBS-045 | 1 | Required |

---

## 11. References

### Normative References

- **[RFC 2119]** Bradner, S., "Key words for use in RFCs to Indicate Requirement Levels", BCP 14, RFC 2119, March 1997. https://www.ietf.org/rfc/rfc2119.txt

- **[GH-AW-OTEL]** GitHub gh-aw Team, "OpenTelemetry Observability Specification". `specs/otel-observability-spec.md`

### Informative References

- **[OTEL-METRICS-PR]** gh-aw, "OTEL metrics support", `github/gh-aw` pull request 78433. https://github.com/github/gh-aw/pull/78433

- **[SLO-OBSERVABILITY]** Microsoft, "Observability in Azure IoT Edge" (happiness factors, SLIs, SLOs; glance, scan, commit). https://learn.microsoft.com/en-us/azure/iot-edge/how-to-observability

- **[GRAFANA-DASHBOARD-JSON]** Grafana Labs, "Dashboard JSON model". https://grafana.com/docs/grafana/latest/dashboards/build-dashboards/view-dashboard-json-model/

- **[PROMETHEUS-ALERTING]** Prometheus Authors, "Alerting rules". https://prometheus.io/docs/prometheus/latest/configuration/alerting_rules/

---

## Appendix A: Source Metrics

This appendix is normative for the names the dashboards query (OBS-021). It lists the gh-aw OpenTelemetry metrics (`specs/otel-observability-spec.md`, introduced by github/gh-aw pull request 78433) in the form the OpenTelemetry Collector's Prometheus exporter produces: dots become `_`, unit suffixes are appended, counters get `_total`.

### A.1 Metrics

| Key | OTEL metric | Prometheus series | Kind | Tier | Measures |
|-----|-------------|-------------------|------|------|----------|
| `jobDuration` | `gh_aw.job.duration` | `gh_aw_job_duration_seconds_{bucket,count,sum}` | histogram | A | Duration of each job; the count is the number of jobs completed, by result |
| `jobErrors` | `gh_aw.job.errors` | `gh_aw_job_errors_total` | counter | A | Job errors |
| `agentTurns` | `gh_aw.agent.turns` | `gh_aw_agent_turns_{bucket,count,sum}` | histogram | A | Agent turns per run |
| `agentDuration` | `gen_ai.invoke_agent.duration` | `gen_ai_invoke_agent_duration_seconds_{bucket,count,sum}` | histogram | A | Agent invocation duration; carries `error_type` and the model |
| `toolCalls` | `gh_aw.tool_calls` | `gh_aw_tool_calls_total` | counter | A | Tool calls, by status (`ok`, `error`) |
| `outputItems` | `gh_aw.workflow.output_items` | `gh_aw_workflow_output_items_total` | counter | A | Safe-output items produced, by safe-output type |
| `tokensInput` | `gen_ai.client.token.usage` | `gen_ai_client_token_usage_total{gen_ai_token_type="input"}` | counter | A | Input tokens, including cache reads |
| `tokensOutput` | same | `...{gen_ai_token_type="output"}` | counter | A | Output tokens |
| `tokensCacheRead` | same | `...{gen_ai_token_type="input_cache_read"}` | counter | A | Cache-read tokens (already counted in `input`) |
| `tokensCacheWrite` | same | `...{gen_ai_token_type="input_cache_write"}` | counter | A | Cache-write tokens (separate from `input`) |
| `creditsLimitExceeded` | `gh_aw.ai.credits.limit_exceeded` | `gh_aw_ai_credits_limit_exceeded_total` | counter | A | Credit-limit-exceeded events |
| `creditsRateLimit` | `gh_aw.ai.credits.rate_limit_errors` | `gh_aw_ai_credits_rate_limit_errors_total` | counter | A | Rate-limit errors |
| `otlpFailures` | `gh_aw.otlp.export.failures` | `gh_aw_otlp_export_failures_total` | counter | A | Failed OTLP exports (trust gate A4) |
| `creditsUsage` | `gh_aw.ai.credits.usage` | `gh_aw_ai_credits_usage_total` | counter | **B** | Credits consumed (defined by the OTEL specification, not emitted yet) |

### A.2 Labels

| Template name | Prometheus label | Meaning |
|---------------|------------------|---------|
| `workflow` | `gh_aw_workflow_name` | Workflow name |
| `job` | `gh_aw_job_name` | Job name (`agent`, `safe_outputs`, ...) |
| `engine` | `gh_aw_engine_id` | Engine |
| `model` | `gen_ai_request_model` | Requested model |
| `result` | `cicd_pipeline_task_run_result` | Job result: `success`, `failure`, `timed_out`, `cancelled` |
| `tool_status` | `gh_aw_tool_status` | `ok` or `error` |
| `output_type` | `gh_aw_safe_output_type` | Safe-output type (for example `noop`, `add_comment`, `report_incomplete`) |
| `error_type` | `error_type` | Agent failure classification |
| `token_type` | `gen_ai_token_type` | `input`, `output`, `input_cache_read`, `input_cache_write` |
| `le` | `le` | Histogram bucket bound |

Metrics carry no run identifier (a label would be unbounded cardinality), so a single run cannot be reached from a metric (Appendix B, G3).

### A.3 Series That MUST NOT Be Queried

A collector configuration may also expose alias or compatibility series. Summing them with the canonical series double-counts, so a conforming generator MUST NOT query them (OBS-021): `gh_aw_run_duration_seconds_*`, `gh_aw_safe_outputs_total`, `gen_ai_client_inference_usage_{input,output,cache_read_input,cache_write_input}_tokens_total` and `gh_aw_tokens_{input,output,cache_read,cache_write}_total`.

### A.4 Token Contract

`input` includes cache reads; cache writes are reported separately (gh-aw `model_costs.cjs`). Total tokens are therefore `input + output + cache_write` (OBS-012). Estimated cost is linear in the four token types: input at the input price, cache reads at the cache-read price instead of the input price, cache writes at the cache-write price, and output at the output price. Prices are dashboard variables in USD per million tokens and default to 0.

---

## Appendix B: Proposed Upstream Metric Changes

Gaps found while designing the dashboards, checked against `specs/otel-observability-spec.md` and the metrics emitter. Each is a proposal to `github/gh-aw`, independent of this specification being accepted.

### B.1 Metric Proposals

| # | Proposal | Type and attributes | Justification |
|---|----------|---------------------|---------------|
| P1 | Emit `gh_aw.ai.credits.usage` | Counter, unit `{credit}`; `gh-aw.workflow.name`, `gh-aw.job.name`, `gen_ai.request.model` | Defined by the OTEL specification but not emitted. Without it, cost can only be estimated from tokens and user-set prices. Enables the Tier B drilldown panels (credits per hour, credits per safe-output item) |
| P2 | Explicit buckets for `gh_aw.agent.turns`: `[1, 2, 3, 5, 8, 13, 21, 34, 55, 89, 144]` | Histogram buckets | Turns reuse seconds-shaped default buckets, so quantiles above 30 turns fall in coarse buckets and the p95 is inaccurate at the high end |
| P3 | Finer buckets for `gh_aw.job.duration` above one hour | Histogram buckets | Defaults are exact enough to one hour; longer jobs are coarse. Low priority |
| P4 | `gh_aw.job.duration` SHOULD carry `gh-aw.job.name` on every observation | Histogram attribute | The metrics specification lists `gh-aw.job.name` on `gh_aw.job.duration` (`specs/otel-observability-spec.md`, section 11.5), and A.2 and the dashboards filter on it (for example `gh_aw_job_name="agent"` for the R1 heatmap). Real data from a live collector does not carry it, so job-filtered panels show No data and `agent` jobs cannot be told apart from `safe_outputs` and other jobs. Synthetic data from the seeder carried the label, which hid the gap. Emit the attribute on every observation, or the dashboards must fall back to unfiltered duration |

### B.2 Gaps That Need Data Beyond OTEL Metrics Today

| # | Gap | Factor | Why it matters | Proposal |
|---|-----|--------|----------------|----------|
| G1 | Event to run-start latency; issue stage dwell time | Responsiveness | "Work moves through the pipeline and does not go stale" is the core responsiveness expectation; R1 measures only job duration | Histogram `gh_aw.run.start_latency` (seconds from triggering event to first job start), or a GitHub Events/Projects data source |
| G2 | Rework cycles (re-opened pull requests, repeated "changes requested") | Quality | Q1 to Q3 see failed runs, not work that completed and was then rejected | Counter `gh_aw.workflow.rework` with the safe-output type as attribute |
| G3 | Run identifier on duration and error metrics | all | The commit tier can only link to a workflow's run list, not the exact run | Attach the run id as an OTLP exemplar on `gh_aw.job.duration` and `gh_aw.job.errors` (not as a label: cardinality) |
| G4 | An explicit `timed_out` result | Availability | A2 reads 0 until a timeout is emitted; none had appeared in real data | Confirm `cicd.pipeline.task.run.result="timed_out"` is emitted when a job hits its timeout |

### B.3 Already Covered; Not Proposed

| Idea | Covered by |
|------|------------|
| Tool name on `gh_aw.tool_calls` | `gen_ai.tool.name` on tool spans; high cardinality for a metric. Use traces or the custom-metric API |
| Safe-output failure counter | `gh_aw.job.errors` with `gh_aw_job_name="safe_outputs"` |
| Harness retry counter | Span events `gh_aw.agent.retry` and `gh_aw.model.retry`: traces and logs, not metrics |
| `error.type` on `gh_aw.job.errors` | `cicd_pipeline_task_run_result` (failure, timed_out, cancelled); `error_type` exists on `gen_ai.invoke_agent.duration` |

---

## Change Log

### Version 0.4.0 (Working Draft) — 2026-12-17

- Renamed the `import` subcommand to `deploy` (`gh aw observability dashboards deploy`). The Go function `Deploy` replaces `Import`.
- Added `--datasource-type` flag and `GRAFANA_DS_TYPE` environment variable to `deploy`. When the type differs from `prometheus` (e.g. `grafana-azureprometheus-datasource` for Azure Managed Grafana), the command patches datasource references and variable filter queries.
- Added minimum-volume guards on T1 and T2 (OBS-046): T1 requires >= 7 successful agent runs in 7d, T2 requires >= 5 agent jobs. Below the threshold, panels show "No data" instead of a misleading 0%.
- Refined A2 and Q1 definitions to clarify that the denominator excludes both cancelled and empty-result jobs.

### Version 0.3.0 (Working Draft) — 2026-12-03

- Renamed the `generate` subcommand to `build` (`gh aw observability dashboards build`). The Go method `Definitions.Generate` is now `Definitions.Build`.
- Added the `extract` subcommand (section 8.2.1) and requirement OBS-045: the reverse of `build`, turning Grafana dashboard JSON back into `slis.yaml` and `dashboards.yaml`. It starts with a subset (panel structure, variables and SLI references; PromQL as literals) and `build`, `extract`, `build` gives identical JSON for the committed dashboards. Added the optional panel field `sort` (table sort column and direction) so extracted tables keep their order, and tests T-OBS-043 to T-OBS-045.
- Section 1.1 frames observability as two dimensions: measuring and monitoring (metrics), and troubleshooting (logs and traces). This specification covers monitoring only; glance, scan and commit are all monitoring tiers, and logs and traces are out of scope (section 1.2). This is why happiness factors, SLIs and SLOs are defined. Cites the Azure IoT Edge observability guidance.
- Renamed the command group to `gh aw observability dashboards` (`build`, `validate`, `deploy`), scoped by topic so that `gh aw observability logs`, `traces` and similar can be added later without breaking changes (section 8).
- Added section 4.3 and requirement OBS-044: JSON Schemas (`slis.schema.json`, `dashboards.schema.json`) for the two definition files, used by `validate`. They live in `observability/grafana/schemas/`, are embedded in the binary (`observability/grafana/embed.go`) and the loader validates the definition files against them; `validate` does the same (OBS-037).
- The Go command implements section 8 (`pkg/cli/observability_command.go`, `pkg/cli/observability/`), and tests T-OBS-028 to T-OBS-042 cover OBS-032 to OBS-042. The dashboard `uid` is constrained to `[A-Za-z0-9_-]{1,40}` because it names the generated file and the Grafana URL.

### Version 0.2.0 (Working Draft) — 2026-12-03

- Added section 8, the experimental `gh aw observability` command (`generate`, `validate`, `deploy`), as a core deliverable rather than a later phase. Added requirements OBS-032 to OBS-042, and OBS-043 (Tier B ratios have no zero-fill), and a proposed `github/gh-aw` repository layout.
- Made the specification self-contained for review: the template function vocabulary is in section 5.2, the source metric and label map and the token contract are in Appendix A, the collector configuration is in section 9.3, and the metric gaps are in Appendix B. Removed references to files in the prototype repository.
- Renumbered Security Considerations, Compliance Testing and References to sections 9 to 11.

### Version 0.1.0 (Working Draft) — 2026-12-03

- Initial publication in the gh-aw W3C-style specification format.
- Defined the SLI table and dashboard structure as declarative `slis.yaml` and `dashboards.yaml` files, with a PromQL template vocabulary expanded by the generator.
- Glance tier is a telemetry-health banner plus one stat per happiness factor (replaces the worst-SLI gauges).
- Normative requirement codes OBS-001 through OBS-032 and test IDs T-OBS-001 through T-OBS-026 established.

---

*Copyright © 2026 GitHub, Inc. All rights reserved.*
