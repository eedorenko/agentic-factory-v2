# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics (head e1503dac + 01e0030b pushed via safe-output)
pr: #608 (title "[Executor #598] ..." so the push tool accepts it)
phase: verification / spec v0.3.0 delivered
checkpoint: Run 31. Reviewer Mediums at e1503dac fixed: Commit row reworded in spec/dashboards.yaml/README/drilldown JSON (01e0030b), PR body refreshed (schemas ARE enforced via tools/schema-lite.mjs per owner 22:28 go-ahead; 181 tests). Waiting for @reviewer re-review, owner k3d smoke-test + sign-off; merge_pr(608) only if a real APPROVED review exists. Fallbacks #619/#621 should be closed unmerged by a human.
runs: 34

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

Run 29 (code part reverted in run 30; schemas now unenforced in prototype): schemas added (slis.schema.json, dashboards.schema.json; $id https://github.com/github/gh-aw/schemas/<name>.schema.json). Schema check runs LAST in parseSlis/parseDashboards so friendly errors win. tools/schema-lite.mjs is a draft-07 subset checker (no deps). Spec test needles: 'schemas validate the definition files'. Owner's gh-aw convention: schemas go:embed, Draft-07.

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

- Run 34 (trigger: reviewer 'review blocked' comment on #623 fallback): no new direction; head 589a5812 verified (181 tests, --check clean); reviewer at this head: 0 findings, COMMENT. No APPROVED review -> no merge. Waiting on owner k3d + sign-off; fallbacks #619/#621/#622/#623 need human closing.
- Run 33 (PR #608 reviewer COMMENT at 7950383f, 0 Med, 1 Low): reworded dashboards.yaml:310 panel question + regenerated drilldown JSON (local 589a5812, pushed via safe-output); 181 tests, --check clean. Still waiting: re-review, owner k3d + sign-off; merge only on APPROVED.
- Run 32 (triggered on fallback #622 reviewer comment): #608 head is 7950383f (Commit wording fixed, 105 tool tests pass, --check clean). #622 is a redundant fallback (2-line extra wording tweak, dirty vs #608); recommend human close unmerged. No code change.
- Run 31: fixed reviewer Mediums (Commit wording, PR body); 181 tests; --check clean. NOTE schema-lite + checkSchema are back in code (owner 22:28 directive).
- Run 30: reverted code from c6da8dca, applied owner correction (monitoring only), b89211ad.
- Run 29: owner's 3 spec changes (framing, dashboards command scope, JSON Schemas) pushed; 181 tests; PR body updated.
- Run 28: trigger #620 merged; verified head 25dc628b (173 tests, --check clean, spec has section 8); asked @reviewer to re-review.
- Run 27: triggered on #619 (stale fallback); no code change; asked human to merge #620 / close #619.
- Run 26: reviewer findings fixed (ratio_strict for Tier B credits; PR body rewritten); commit b17fc4a9; 173 tests.
- Run 25 (PR #618 merged trigger): confirmed #618 was a fallback merged into #608 branch, not main; verified tests; no APPROVED review yet; status comment posted.
- Run 24: YAML refactor + spec rewrite pushed (cff7751c); 171 tests, --check clean.
- Run 23: reviewer COMMENTED at 6f5cfd3c; waiting on human live check.
- Run 22: reapplied review fixes (6f5cfd3c), renamed PR, pushed.
