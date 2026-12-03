---
title: Grafana Dashboards for gh-aw OTEL Metrics Specification
description: Formal W3C-style specification for the SLO/SLI-driven Grafana dashboards, SLI definitions and alert rules generated from gh-aw OpenTelemetry metrics
sidebar:
  order: 1010
---

# Grafana Dashboards for gh-aw OTEL Metrics Specification

**Version**: 0.1.0
**Status**: Working Draft
**Latest Version**: https://github.com/github/gh-aw/blob/main/specs/grafana-dashboards-spec.md
**Editors**: GitHub gh-aw Team (GitHub, Inc.)
**Publication Date**: 2026-12-03

---

## Abstract

This specification defines how GitHub Agentic Workflows (gh-aw) operators observe a fleet of agentic workflows with Grafana. It defines a declarative data model, in two YAML files, for service level indicators (SLIs), service level objectives (SLOs), dashboards and alert rules. It also defines the processing model that turns those files into importable Grafana dashboard JSON and Prometheus alert rules, and the three-tier dashboard structure (glance, scan, commit) that the generator produces.

Dashboards start from what the consumers of gh-aw workflows expect (happiness factors) rather than from the list of available metrics. Every panel traces to a happiness factor, an SLI and an SLO. The source metrics are those emitted by gh-aw as OpenTelemetry metrics (`specs/otel-observability-spec.md`) and exported to Prometheus.

## Status of This Document

This is a Working Draft. It describes the dashboards contributed to `github/gh-aw` and the generator that builds them, and it is expected to change with maintainer feedback and with operational experience. SLO thresholds in this version are initial defaults chosen without a measured baseline (see OBS-030). The generator is a Node.js script today; a future `gh aw observability` CLI subcommand is expected to read the same YAML definition files (see section 5.1).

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
8. [Security Considerations](#8-security-considerations)
9. [Compliance Testing](#9-compliance-testing)
10. [References](#10-references)
11. [Change Log](#change-log)

---

## 1. Introduction

### 1.1 Purpose

Operators of a fleet of agentic workflows need to know whether the fleet is delivering work reliably, not which metrics exist. A dashboard organised by metric answers "what is emitted?"; a dashboard organised by happiness factor answers "are the people relying on this fleet satisfied, and if not, where do I look?".

This specification applies the SLO/SLI methodology, glance, scan and commit, to the metrics gh-aw emits:

1. **Glance**: one screen answers "is everything OK?".
2. **Scan**: one dashboard per happiness factor answers "which workflows violate the SLO, and since when?".
3. **Commit**: one dashboard answers "why is this workflow violating the SLO?".

### 1.2 Scope

This specification covers:

- The SLI definition file (`definitions/slis.yaml`) and the dashboard definition file (`definitions/dashboards.yaml`)
- The PromQL template vocabulary used by SLI and panel expressions
- The generator that produces Grafana dashboard JSON (schema 39) and Prometheus alert rules
- The structure, panels, variables and links of the seven generated dashboards
- The generated alert rules
- Conformance requirements and test procedures

This specification does NOT cover:

- The emission of metrics by gh-aw (see `specs/otel-observability-spec.md`)
- The OpenTelemetry collector or Prometheus deployment, beyond the prerequisites in section 8.3
- Log and trace dashboards (only metrics are covered)
- Signals that are not OpenTelemetry metrics, such as issue-board dwell time or rework cycles (see `observability/grafana/METRICS-PROPOSAL.md`)
- The `gh aw observability` CLI (a separate, later phase)

### 1.3 Design Goals

1. **Factor first.** Panels MUST derive from happiness factors, not from metric names.
2. **One source of truth.** A threshold change MUST be one edit and MUST update tiles, table colours, SLO lines and alert rules together.
3. **Declarative.** Definitions MUST be data (YAML), so a tool other than the reference generator can read them.
4. **Honest about missing data.** A quiet fleet MUST show "No data", not a healthy-looking zero.
5. **Prometheus metrics only.** SLIs MUST NOT depend on data that is not an exported OTEL metric.

---

## 2. Conformance

### 2.1 Conformance Classes

This specification defines two conformance classes:

- A **conforming definition set** is a pair of YAML files (`slis.yaml`, `dashboards.yaml`) that satisfies the requirements of section 4.
- A **conforming generator** reads a conforming definition set and satisfies the requirements of sections 5 to 8. The generated dashboards and alert rules MUST satisfy sections 6 and 7.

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

---

## 4. Data Model

Both files are YAML documents. Unknown fields at any level MUST be rejected (OBS-001). The files live in `observability/grafana/definitions/`.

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

**Dashboard fields**: `uid`, `title`, `description`, `tier`, `variables` and `panels` are REQUIRED. `tags`, `filters` (variables whose `label=~"$variable"` matcher is added to every series), `window` (default window for template calls) and `sections` (titled, optionally collapsed rows after the panels) are OPTIONAL.

**Panel fields**: `viz` is REQUIRED and MUST be one of `stat`, `table`, `timeseries`, `heatmap`, `bargauge`, `piechart` (OBS-008). A panel MUST have `targets` or `slis`. Every generated panel MUST have a `title` and a `question` (OBS-008); both are derived when the panel is derived from SLIs (section 5.3). Other fields: `slis`, `at`, `w`, `h`, `link` (`actions` or a factor key), `targets` (`[{expr, legend}]`), `columns`, `unit`, `decimals`, `min`, `max`, `stack`, `thresholds`, `threshold_base`, `text_mode`, `mappings`, `transformations`, `overrides`, `instant`, `filters`, `note`, `tier` (`A` or `B`, default `A`).

**Requirements**

- **OBS-001**: A definition file MUST be rejected when it contains a field that this specification does not define.
- **OBS-002**: SLI ids MUST be unique and match one uppercase letter followed by digits. Alert names MUST be unique.
- **OBS-003**: A non-informational SLI MUST define `dir` (`min` or `max`) and a numeric `slo`. When `amber` is defined it MUST lie beyond the SLO: below it for `min`, above it for `max`.
- **OBS-004**: An informational SLI MUST NOT define `dir`, `slo`, `amber` or `alert`.
- **OBS-005**: Every SLI `expr` MUST expand without error at fleet scope and at workflow scope.
- **OBS-006**: An alert's `severity` MUST be one of `info`, `warning`, `critical`, and an alert with `min_jobs` MUST define `window`.
- **OBS-007**: Dashboard `uid` and `title` MUST each be unique across the definition set, `tier` MUST be one of `glance`, `scan`, `commit`, and every factor's `dashboard` MUST be the uid of a defined dashboard.
- **OBS-008**: A panel MUST define `viz` from the allowed set and either `targets` or `slis`, and the generated panel MUST have a title and a question. A panel referencing an unknown SLI, link, filter variable or dashboard variable MUST be rejected.

---

## 5. Processing Model

The generator reads the definition set and writes one JSON file per dashboard to `dashboards/` and one Prometheus rule file to `alerts/alerts.rules.yml`.

### 5.1 Stages

1. **Parse**: both YAML files are parsed as data. The reference generator uses a small dependency-free parser for the YAML subset the files use; any YAML 1.2 parser yields the same data.
2. **Validate**: the requirements of section 4 are checked. The first error aborts generation with the file, the SLI or panel, and the problem.
3. **Expand**: template calls are expanded (section 5.2).
4. **Build**: panels are derived or taken as written (section 5.3), laid out and rendered as Grafana JSON (section 5.4). Alert rules are rendered (section 7).
5. **Write or check**: files are written, or with `--check` compared with the committed files; a difference fails the run (OBS-010).

### 5.2 Template Expansion

An `expr` is PromQL text with `{{function arg ...}}` calls. Calls nest. Arguments are whitespace-separated and are a label matcher or option (`key=value`, `key!=value`), a nested call, or a quoted PromQL fragment (`"{{jobs window=7d}} / 7"`). The function vocabulary and its option names are defined in `observability/grafana/definitions/README.md`.

The **caller** supplies the scope; the template does not. At fleet scope no filter is added and the result is one value. At workflow scope the dashboard's `filters` (for example `$workflow`) are added and the result is grouped by workflow. The same SLI template therefore serves the glance tier and the scan tier.

The window of a call is, in order of precedence: the call's `window=`, the scope's window (an alert's `window`, or the dashboard's `window`), then `$slo_window`.

**Requirements**

- **OBS-009**: An unknown template function, label name, metric key or option MUST fail generation. Text outside `{{ }}` MUST be copied unchanged.
- **OBS-011**: `ratio NUM DEN` MUST expand so that the result has no value when `DEN` is 0 and is 0 when `NUM` is absent and `DEN` is positive.
- **OBS-012**: `total_tokens` MUST equal input plus output plus cache-write tokens, and MUST NOT add cache-read tokens, because the `input` token type already includes cache reads (gh-aw `model_costs.cjs`). A missing cache-write series MUST count as 0.
- **OBS-013**: The token type values used in queries MUST equal the values the gh-aw emitter writes (`input`, `output`, `input_cache_read`, `input_cache_write`).
- **OBS-014**: Fleet-scope expansions MUST NOT contain `$workflow` or any other dashboard filter.
- **OBS-032**: A ratio whose numerator is a Tier B metric MUST use `ratio_strict NUM DEN`, which has no value when `NUM` is absent or `DEN` is 0, so a metric that is not emitted yet is never shown as a healthy 0.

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

- **OBS-010**: Regenerating from the committed definitions MUST reproduce the committed dashboards and alert rules, and the generator MUST offer a check mode that fails when they differ.
- **OBS-015**: A value exactly equal to the SLO MUST count as met. For a ceiling, the first breach step MUST be the smallest representable amount above the SLO (one more for `integer` SLIs).

---

## 6. Dashboard Specification

### 6.1 Tiers

| Tier | Dashboard (uid) | Question |
|------|-----------------|----------|
| Glance | `gh-aw-slo-overview` | Is the fleet meeting expectations right now, and which factor is not? |
| Scan | `gh-aw-slo-availability`, `-responsiveness`, `-throughput`, `-quality`, `-cost` | Which workflows violate this SLO, and since when? |
| Commit | `gh-aw-workflow-drilldown` | Why is this workflow violating the SLO? |

### 6.2 Happiness Factors, SLIs and SLOs

SLOs below are the initial defaults in `slis.yaml`. The SLO window is `$slo_window` (default `7d`).

| Factor | SLI | Definition | SLO | Amber |
|--------|-----|------------|-----|-------|
| Availability | A1 Fleet liveness | jobs reported in the last 6h | >= 1 | n/a |
| | A2 Timeout ratio | `timed_out` jobs / non-cancelled jobs | <= 2% | <= 4% |
| | A3 Silent workflows | active in 7d, silent in 24h | informational | n/a |
| | A4 Telemetry health | OTLP export failures in 1h (trust gate) | 0 | n/a |
| Responsiveness | R1 Agent job p95 | p95 of `agent` job duration | <= 20 min | <= 25 min |
| | R2 Agent job p50 | median | informational | n/a |
| Throughput | T1 Throughput vs baseline | successful agent runs, 24h / 7d daily average | >= 60% | >= 40% |
| | T2 Productive outputs per run | non-`noop` safe outputs / agent runs | >= 0.5 | >= 0.3 |
| Quality | Q1 Job success ratio | successful / non-cancelled jobs | >= 95% | >= 90% |
| | Q2 Tool call success ratio | `ok` / all tool calls | >= 90% | >= 80% |
| | Q3 Incomplete-run rate | `report_incomplete` outputs / agent runs | <= 5% | <= 10% |
| Cost efficiency | C1 Tokens per output vs baseline | 7d tokens per output / 28d | <= 1.5x | <= 2x |
| | C2 Burn rate vs baseline | 24h tokens / 7d daily average | <= 2x | <= 3x |
| | C3 Cache hit ratio | cache-read / input tokens | >= 40% | >= 20% |
| | C4 Credit and rate-limit events | limit-exceeded + rate-limit errors | 0 | n/a |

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
- **OBS-021**: Queries MUST use only metric names from the name map in `definitions/common.mjs` and MUST NOT use alias or compatibility series (summing them double-counts). A Tier B metric MUST appear only in a collapsed Tier B row.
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

## 8. Security Considerations

### 8.1 Definitions Are Data

The generator MUST treat both YAML files as data. It MUST NOT evaluate, `eval` or import code from them, and it MUST NOT perform network access. Template functions are a fixed vocabulary implemented by the generator; a definition cannot add one. This keeps a contributed definition file reviewable as configuration rather than as a program.

- **OBS-027**: The generator MUST NOT execute code from definition files and MUST NOT access the network.

### 8.2 Credentials

Generated dashboards and alert rules MUST NOT embed credentials, tokens or hostnames. The optional smoke-test tool reads its Grafana URL and token from environment variables only and MUST NOT write them to output.

- **OBS-028**: Generated artefacts MUST NOT contain credentials.

### 8.3 Collector Prerequisites and Synthetic Data

gh-aw emits delta temporality. A delta-to-cumulative step is REQUIRED before the Prometheus exporter, otherwise `rate()` and `increase()` return wrong values; see `observability/grafana/README.md` for a working collector configuration. Data from the bundled seed tool is synthetic and MUST be labelled as such in its output.

- **OBS-029**: Synthetic metric output MUST be labelled as synthetic.

### 8.4 Threshold Tuning

SLO thresholds in this version are defaults chosen without a measured baseline.

- **OBS-030**: Operators SHOULD tune absolute SLO thresholds after a week of real data. Relative SLOs (T1, C1, C2) compare the fleet with its own trailing baseline for that reason.

---

## 9. Compliance Testing

Tests are run with `npm test` and live in `observability/grafana/tools/`: `definitions.test.js` for the definition set, parser and templates, and `generate.test.js` for the generated artefacts. A traceability test fails if a requirement is missing from the matrix, or if a listed test no longer exists.

### 9.1 Test Requirements

| Test ID | Requirement(s) | Verifies | Test title contains |
|---------|----------------|----------|---------------------|
| T-OBS-001 | OBS-001 | Unknown fields are rejected in both files | `rejects unknown fields` |
| T-OBS-002 | OBS-002 | SLI ids and alert names are unique | `ids and alert names are unique` |
| T-OBS-003 | OBS-003 | Direction, SLO and amber placement are validated | `every SLI has a factor, query, and a coherent SLO` |
| T-OBS-004 | OBS-004 | Informational SLIs cannot carry an SLO or alert | `informational SLIs cannot carry` |
| T-OBS-005 | OBS-005 | Every SLI expands at both scopes with no template left over | `leaves no unexpanded template` |
| T-OBS-006 | OBS-006 | Alert severity and `min_jobs` window are validated | `alert rules need a window` |
| T-OBS-007 | OBS-007 | Unique uid and title; every factor has a scan dashboard | `every factor must have its scan dashboard` |
| T-OBS-008 | OBS-008 | Panel viz, targets or SLIs, question and title; unknown references rejected | `a panel needs targets or SLIs` |
| T-OBS-009 | OBS-009 | Unknown template function, label, metric key rejected | `errors name the problem` |
| T-OBS-010 | OBS-010 | Committed JSON and alerts are fresh and deterministic | `committed dashboard JSON is fresh` |
| T-OBS-011 | OBS-011 | Ratio shows no data for a zero denominator | `ratio shows no data` |
| T-OBS-012 | OBS-012 | Total tokens add cache writes, not cache reads | `total_tokens adds cache writes` |
| T-OBS-013 | OBS-013 | Token types match the emitter | `token-type filters match the values gh-aw emits` |
| T-OBS-026 | OBS-032 | Tier B ratios show no data while the metric is absent | `tier B ratio panels show no data` |
| T-OBS-014 | OBS-014 | Fleet queries have no `$workflow` | `fleet queries carry no $workflow filter` |
| T-OBS-015 | OBS-015 | Threshold steps put the SLO on the met side | `threshold steps colour the right side of the SLO` |
| T-OBS-016 | OBS-016, OBS-017, OBS-031 | Glance banner and one stat per factor, linking to scan | `glance: telemetry banner plus five factor stat panels` |
| T-OBS-018 | OBS-018 | Scan table sorted worst first, drilldown link, SLO line | `scan: every panel traces to SLI ids of its own factor` |
| T-OBS-019 | OBS-019 | Every SLI is on its factor's scan dashboard | `is shown on a scan dashboard` |
| T-OBS-020 | OBS-020 | Panel descriptions, units, `noValue`, no null-to-zero | `every panel has description, unit, datasource variable and noValue` |
| T-OBS-021 | OBS-021 | Metric names from the map, no aliases, Tier B only in its row | `metrics come from the name map` |
| T-OBS-022 | OBS-022 | Data source variable, defined variables, no overlap | `unique panel ids and no overlapping gridPos` |
| T-OBS-023 | OBS-023 | Commit dashboard variables and Actions link | `commit: drilldown has workflow/job/model variables` |
| T-OBS-024 | OBS-024, OBS-026 | One rule per SLI alert, thresholds from the table, no Tier B | `alerts: one rule per SLI alert` |
| T-OBS-025 | OBS-025 | Minimum-job guard on ratio and quantile alerts | `require a minimum job count` |

OBS-027 to OBS-030 are verified by review: the generator imports no network or `eval` facility, the artefacts are inspected for credentials, and the seed tool's output header is checked. OBS-030 is a SHOULD and is operator practice.

### 9.2 Compliance Checklist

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
| OBS-032 Tier B ratios have no zero-fill | T-OBS-026 | 1 | Required |

---

## 10. References

### Normative References

- **[RFC 2119]** Bradner, S., "Key words for use in RFCs to Indicate Requirement Levels", BCP 14, RFC 2119, March 1997. https://www.ietf.org/rfc/rfc2119.txt

- **[GH-AW-OTEL]** GitHub gh-aw Team, "OpenTelemetry Observability Specification". `specs/otel-observability-spec.md`

### Informative References

- **[OTEL-METRICS-PR]** gh-aw, "OTEL metrics support", `github/gh-aw` pull request 78433. https://github.com/github/gh-aw/pull/78433

- **[SLO-OBSERVABILITY]** Microsoft, "Observability in Azure IoT Edge" (happiness factors, SLIs, SLOs; glance, scan, commit). https://learn.microsoft.com/en-us/azure/iot-edge/how-to-observability

- **[GRAFANA-DASHBOARD-JSON]** Grafana Labs, "Dashboard JSON model". https://grafana.com/docs/grafana/latest/dashboards/build-dashboards/view-dashboard-json-model/

- **[PROMETHEUS-ALERTING]** Prometheus Authors, "Alerting rules". https://prometheus.io/docs/prometheus/latest/configuration/alerting_rules/

---

## Change Log

### Version 0.1.0 (Working Draft) — 2026-12-03

- Initial publication in the gh-aw W3C-style specification format.
- Moved the SLI table and dashboard structure from `.mjs` modules to declarative `definitions/slis.yaml` and `definitions/dashboards.yaml`, with a PromQL template vocabulary expanded by the generator.
- Glance tier is a telemetry-health banner plus one stat per happiness factor (replaces the worst-SLI gauges).
- Normative requirement codes OBS-001 through OBS-032 and test IDs T-OBS-001 through T-OBS-026 established.

---

*Copyright © 2026 GitHub, Inc. All rights reserved.*
