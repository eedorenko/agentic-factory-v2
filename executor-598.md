# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics (local f61c050f = merge of PR head ddf3aaf + refactor cff7751c; pushed run 25 via push_to_pull_request_branch)
pr: #608 (title "[Executor #598] ..." so the push tool accepts it)
phase: verification / maintainer-feedback refactor delivered
checkpoint: Verify #608 head is f61c050f (run 24 push had gone to fallback PR #618 - ask to close it unmerged). Then wait for @reviewer re-review of the YAML refactor head. If APPROVED review exists (get_reviews state), merge_pr(608) + @executor comment; then Run B (Testing -> Done). Human k3d live check of smoke test + panel rendering still pending. Next possible work: any gh-aw maintainer follow-up (Go CLI phase is separate, not ours yet).
runs: 25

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

- Run 25: run-24 push had diverged -> fallback PR #618. Merged origin head (ddf3aaf) into cff7751c (kept refactor side), 171 tests + --check clean, pushed to #608 (fast-forward).
- Run 24: YAML refactor + spec rewrite pushed (cff7751c); 171 tests, --check clean.
- Run 23: reviewer COMMENTED at 6f5cfd3c; waiting on human live check.
- Run 22: reapplied review fixes (6f5cfd3c), renamed PR, pushed.
