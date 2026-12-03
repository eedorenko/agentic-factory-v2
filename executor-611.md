# State

issue: #611
branch: executor/611-write-an-end-to-end-guide-visualizing-gh-aw-metrics-with-prometheus-and-grafana
pr: created in run 1 (number unknown at write time; look up by branch)
phase: verification (PR open, awaiting review)
checkpoint: Wait for @reviewer. If APPROVED review exists, merge_pr, then Run B. If changes requested, edit docs/guides/visualizing-gh-aw-metrics-prometheus-grafana.md or observability/collector/otel-collector.yaml and push_to_pull_request_branch (repo eedorenko/agentic-factory-v2).
runs: 1

# Understanding

- Deliverables: docs/guides/visualizing-gh-aw-metrics-prometheus-grafana.md, observability/collector/otel-collector.yaml. Docs only.
- Sources of truth: contrib/gh-aw/actions/setup/js/otlp_metrics.cjs (emitter), specs/otel-observability-spec.md 11.5, docs/.../reference/open-telemetry.mdx (metrics table lines 397-427), model_costs.cjs (token contract).
- #608 dashboard toolkit is on origin/executor/598-... (not main). Its README/spec/slo.mjs hold SLI table; guide section 5 summarises it.
- Key finding: gen_ai.invoke_agent.duration not emitted in gh-aw sources, but #608 dashboards query it (drilldown agent failures by error_type). Flagged in guide + PR.
- Clean-cluster test not possible from sandbox; flagged as open item for human.

# Plan

Done: guide, collector manifest, PR. Remaining: review feedback, merge flow, human cluster test.

# Decisions

- Manifest uses `delta_to_cumulative` (tested on v0.164.0 per #608/#609); guide documents both spellings.
- Added max_stale 180m (not in issue config; from processor behaviour, untested) and flagged it in the PR.

# Failed approaches

none

# Run log

- Run 1: researched, wrote guide + manifest, npm test 76/76, opened PR, board -> In Review.
