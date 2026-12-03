# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics (origin head 3d7c8a90 = fallback #618 merged, contains YAML refactor cff7751c)
pr: #608 (title "[Executor #598] ..." so the push tool accepts it)
phase: verification / spec v0.3.0 delivered
checkpoint: Run 30. Fixed reviewer's CHANGES_REQUESTED on c6da8dca: reverted code (definitions.mjs/test, schema-lite.mjs, yaml-lite comment) per owner's spec-only directive; commit tier now Monitoring (logs/traces out of scope, sec 1.2); Azure IoT Edge URL in sec 1.1; OBS-044 test now 'Planned (Go validate test)', T-OBS-027 removed. Commit 9a21c9f2 pushed, 176 tests. Next: wait for @reviewer re-review + owner sign-off; if an APPROVED review exists then merge_pr(608).
runs: 30

# Understanding

- Maintainer feedback (comment 2026-12-03, gh-aw#80841): YAML definitions (slis.yaml, dashboards.yaml) + {{template}} PromQL vocabulary, JS generator reads YAML, spec in W3C-style format with OBS-NNN ids. DONE in cff7751c.
- Layout: observability/grafana/{definitions/{slis.yaml,dashboards.yaml,README.md(template reference),common.mjs(metric/label name map)}, tools/{generate.mjs,definitions.mjs(loader+validator+panel derivation),templates.mjs,yaml-lite.mjs,smoke-test.mjs,seed-metrics.mjs, *.test.js}, dashboards/*.json GENERATED, alerts GENERATED}. specs/grafana-dashboards-spec.md. Regenerate: node observability/grafana/tools/generate.mjs; check --check; npm test (171 pass).
- Token contract: input includes cache reads; cache writes separate; types input/output/input_cache_read/input_cache_write.
- Glance = banner + 5 stat panels (primary SLIs A2,R1,T1,Q1,C2). Gauge/worst-SLI code was removed (reviewer's dead-code finding).
- spec.test.js enforces spec format, OBS ids sequential, checklist coverage, matrix "Test title contains" needles exist in tests, SLO/alert tables match slis.yaml. Keep needles in sync when renaming tests.
- push_to_pull_request_branch needs repo=eedorenko/agentic-factory-v2 and PR title starting "[Executor".
- Bash heredocs with backticks/$ are blocked by the sandbox: use create/edit tools for files. create can't overwrite: git rm first.
- promql-parser venv at /tmp/gh-aw/agent/v (ephemeral); all 101 queries parse.

# Plan

Run 29: schemas added (slis.schema.json, dashboards.schema.json; $id https://github.com/github/gh-aw/schemas/<name>.schema.json). Schema check runs LAST in parseSlis/parseDashboards so friendly errors win. tools/schema-lite.mjs is a draft-07 subset checker (no deps). Spec test needles: 'schemas validate the definition files'. Owner's gh-aw convention: schemas go:embed, Draft-07.

Done run 24: YAML refactor, templates, spec rewrite, tests, regenerated output (semantically identical queries; changed: C2 suffix/decimals fix, matcher order/commas, ratio shape in drilldown, ASCII punctuation in descriptions), README fixes.
Remaining: re-review, human live check, merge flow.

# Decisions

- Own tiny YAML parser (yaml-lite.mjs) to keep repo dependency-free; verified identical to PyYAML on both files. Files stay standard YAML for the future Go CLI.
- Drilldown also moved to dashboards.yaml (maintainers want all definitions declarative).
- Scope (fleet/workflow) is supplied by caller ctx, not the template, so one SLI template serves glance and scan.
- Drilldown failure-rate / failure-by-model now use {{ratio}} (zero-filled numerator, equivalent to prior or-zero form).

# Failed approaches

- Moving common.mjs into tools/ (reverted; it is the metric name map).

# Run log

- Run 30: reviewer's 2 High + 1 Medium fixed (spec-only; commit=monitoring; Azure ref); 176 tests; commit 9a21c9f2.
- Run 29: owner's 3 spec changes (framing, dashboards command scope, JSON Schemas) pushed; 181 tests; PR body updated.
- Run 28: trigger #620 merged; verified head 25dc628b (173 tests, --check clean, spec has section 8); asked @reviewer to re-review.
- Run 27: triggered on #619 (stale fallback); no code change; asked human to merge #620 / close #619.
- Run 26: reviewer findings fixed (ratio_strict for Tier B credits; PR body rewritten); commit b17fc4a9; 173 tests.
- Run 25 (PR #618 merged trigger): confirmed #618 was a fallback merged into #608 branch, not main; verified tests; no APPROVED review yet; status comment posted.
- Run 24: YAML refactor + spec rewrite pushed (cff7751c); 171 tests, --check clean.
- Run 23: reviewer COMMENTED at 6f5cfd3c; waiting on human live check.
- Run 22: reapplied review fixes (6f5cfd3c), renamed PR, pushed.

# Owner directives (live)

- 2026-12-03 21:40: spec ONLY, do not touch code. 21:42 correction: monitoring=metrics (glance/scan/commit all monitoring); troubleshooting=logs+traces, out of scope. Schema files exist but prototype loader does not read them (schema-lite removed).
