# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics (local ada699ee pushed via safe-output)
pr: #608 (title "[Executor #598] ..." so the push tool accepts it)
phase: verification / spec v0.3.0 + reference CLI delivered
checkpoint: DORMANT awaiting owner (k3d check, close #619/#621/#622/#623/#624, sign-off on #598). Do not self-trigger. Prior Run 35: fixed reviewer MEDIUM on ada699ee (smoke-test.mjs no longer hard-codes allowInsecureHttp; test added in cli.test.js; 204 tests), commit 22d66e96 pushed via safe-output, PR body refreshed. Prior: Run 34. Owner asked (23:31) to delete common.mjs, clean tools/, build reference CLI. Done in ada699ee, 203 tests. Waiting for @reviewer re-review, owner k3d smoke-test (now `cli.mjs dashboards import --verify`) and sign-off. merge_pr(608) only if a real APPROVED review exists. Fallbacks #619/#621/#622/#623 should be closed unmerged by a human.
runs: 37

# Understanding

- Layout: observability/grafana/{definitions/{slis.yaml,dashboards.yaml,README.md}, schemas/*.schema.json, tools/{cli.mjs (entry: dashboards generate|validate|import, run(argv, io) testable in-process), generate.mjs (pure engine, generateOutputs), definitions.mjs (loader: loadDefinitions(dir), validateDefinitions(dir), DefinitionError.issues {file,path,message}, VARIABLES), templates.mjs (METRICS/LABELS name map + template functions), grafana.mjs (client, verify), smoke-test.mjs (wrapper), seed-metrics.mjs, yaml-lite.mjs, schema-lite.mjs, *.test.js}, dashboards/*.json GENERATED, alerts GENERATED}.
- Regenerate: node observability/grafana/tools/cli.mjs dashboards generate; check with --check; npm test (203 pass).
- Spec section 10 matrix: T-OBS-028..042 map to cli.test.js titles; spec.test.js enforces needles exist in definitions/generate/cli tests. Keep needles in sync when renaming tests.
- Token contract: input includes cache reads; cache writes separate.
- push_to_pull_request_branch needs repo=eedorenko/agentic-factory-v2 and PR title starting "[Executor".
- Use create/edit tools for files (python/sed edits are discouraged). create can't overwrite: git rm first, and do not run rm and create in parallel.
- Owner's gh-aw convention: schemas go:embed, Draft-07. Spec covers monitoring only (no logs/traces).

# Plan

Remaining: re-review of ada699ee, human live check, merge flow. Go rewrite for gh-aw is a separate step (not this PR).

# Decisions

- Own tiny YAML parser and schema checker to stay dependency-free.
- cli.mjs accepts an optional leading `observability` word; `run()` takes io for in-process tests.
- Dashboard uid pattern added to schema (names output file and URL).
- smoke-test.mjs kept as thin wrapper over grafana.mjs (owner-run live check still uses it).

# Failed approaches

- Moving common.mjs into tools/ (run ~22) was reverted then; owner now explicitly wants it removed, folded into templates.mjs/definitions.mjs.

# Run log

- Run 37: triggered by reviewer clarification (complex => COMMENT only; merge gate = owner sign-off). No code change; posted dormant status (no @executor).
- Run 36: no code change; reviewer 0 findings at 6d9a8fca, waiting on human k3d check + sign-off; no APPROVED review.
- Run 35: smoke-test http guard fix (22d66e96), PR body refreshed (204 tests).
- Run 34: removed common.mjs, built cli.mjs + grafana.mjs + cli.test.js, spec section 10 updated, docs updated, 203 tests; pushed ada699ee.
- Run 33: reworded dashboards.yaml:310; reviewer 0 findings at 589a5812.
- Run 32: triggered on fallback #622; no code change.
- Run 31: fixed reviewer Mediums (Commit wording, PR body).
