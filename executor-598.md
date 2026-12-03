# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics (origin head 3d7c8a90 = fallback #618 merged, contains YAML refactor cff7751c)
pr: #608 (title "[Executor #598] ..." so the push tool accepts it)
phase: verification / maintainer-feedback refactor delivered
checkpoint: Run 28. #620 now MERGED into #608 branch (head 25dc628b). Verified: spec has section 8 (gh aw observability, experimental), 1.2 exclusion gone, 173 tests pass, --check clean, PR body current (OBS-001..043). Asked @reviewer to re-review 25dc628b and @eedorenko to confirm keeping b17fc4a code fix + run k3d live check + close fallbacks #615/616/618/619/620. When reviewer APPROVED: merge_pr(608) + @executor comment; then Run B (Testing -> Done).
runs: 28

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

- Run 28: triggered by reviewer comment on stale b17fc4a; head already 25dc628b with spec v0.2.0; verified, no code change, requested re-review.
- Run 27: triggered on #619 (stale fallback); no code change; asked human to merge #620 / close #619.
- Run 26: reviewer findings fixed (ratio_strict for Tier B credits; PR body rewritten); commit b17fc4a9; 173 tests.
- Run 25 (PR #618 merged trigger): confirmed #618 was a fallback merged into #608 branch, not main; verified tests; no APPROVED review yet; status comment posted.
- Run 24: YAML refactor + spec rewrite pushed (cff7751c); 171 tests, --check clean.
- Run 23: reviewer COMMENTED at 6f5cfd3c; waiting on human live check.
- Run 22: reapplied review fixes (6f5cfd3c), renamed PR, pushed.
