# State

issue: #611 (PR #614)
branch: executor/611-write-an-end-to-end-guide-visualizing-gh-aw-metrics-with-prometheus-and-grafana
pr: #614
phase: verification (awaiting re-review of 2e10136)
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
- run 3: addressed Copilot+reviewer feedback.
- run 4: reviewer HIGH (guide smoke-test lacked --no-import) fixed in 2e10136, pushed.
