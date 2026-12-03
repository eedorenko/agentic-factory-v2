# State

issue: #611 (PR #614)
branch: executor/611-write-an-end-to-end-guide-visualizing-gh-aw-metrics-with-prometheus-and-grafana
pr: #614
phase: verification (awaiting re-review of d92b7fd)
checkpoint: Wait for reviewer re-review on #614. If APPROVED review exists, call merge_pr then post @executor; then post-merge Run B (Testing -> Done). Cannot do clean-cluster test (human item).
runs: 4

# Understanding
- Docs only: docs/guides/visualizing-gh-aw-metrics-prometheus-grafana.md, observability/collector/otel-collector.yaml.
- Grafana toolkit (#608) is NOT on this branch; guide says so.
- Upstream collector-contrib metadata: type=delta_to_cumulative, deprecated_type=deltatocumulative.

# Decisions
- Addressed 4 Copilot threads + reviewer findings: processor name, nop traces/logs pipelines, Recreate strategy, smoke-test --no-import warning, seeder isolation, dropped #609 citations.
- max_stale 180m remains untested (documented in PR body).

# Run log
- run 3: addressed review feedback, committed locally, pushed via push_to_pull_request_branch.
- run 4: reviewer asked --no-import in smoke-test block; added both commands (live vs disposable), npm test 76/76, pushed.
