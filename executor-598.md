# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics (local commit on top of ada699ee, pushed via safe-output)
pr: #608 (title "[Executor #598] ..." so the push tool accepts it)
phase: verification / spec v0.3.0 + reference CLI delivered
checkpoint: Run 35. Fixed reviewer Medium (smoke-test.mjs no longer hard-codes allowInsecureHttp; flag --allow-insecure-http; test in cli.test.js; README). 204 tests. PR body updated (dashboards generate --check, 204 count). Waiting for @reviewer re-review, owner k3d smoke-test (`cli.mjs dashboards import --verify`) and sign-off. merge_pr(608) only if a real APPROVED review exists. Fallbacks #619/#621/#622/#623 should be closed unmerged by a human.
runs: 35

# Understanding

- Layout: observability/grafana/{definitions/{slis.yaml,dashboards.yaml,README.md}, schemas/*.schema.json, tools/{cli.mjs (entry: dashboards generate|validate|import, run(argv, io) testable in-process), generate.mjs (pure engine, no main), definitions.mjs, templates.mjs, grafana.mjs (client, checkBaseUrl loopback guard), smoke-test.mjs (wrapper), seed-metrics.mjs, yaml-lite.mjs, schema-lite.mjs, *.test.js}, dashboards/*.json GENERATED, alerts GENERATED}.
- Regenerate: node observability/grafana/tools/cli.mjs dashboards generate; check with --check; npm test (204 pass). Do NOT run bare `node --test` inside tools/ (runs smoke-test.mjs).
- Spec section 10 matrix: T-OBS-028..042 map to cli.test.js titles; spec.test.js enforces needles.
- push_to_pull_request_branch needs repo=eedorenko/agentic-factory-v2 and PR title starting "[Executor".
- Use create/edit tools for files. Owner convention: schemas go:embed Draft-07; spec covers monitoring only.

# Plan

Remaining: re-review, human live check, merge flow. Go rewrite for gh-aw is a separate step.

# Decisions

- Own tiny YAML parser and schema checker (dependency-free).
- smoke-test.mjs kept as thin wrapper over grafana.mjs.

# Failed approaches

- none active

# Run log

- Run 35: smoke-test insecure-http fix + test; PR body refreshed.
- Run 34: removed common.mjs, built cli.mjs + grafana.mjs; pushed ada699ee.
- Run 33: reworded dashboards.yaml:310; reviewer 0 findings at 589a5812.
- Run 32: fallback #622 trigger; no code change.
