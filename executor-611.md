# State

issue: #611 (PR #614)
branch: executor/611-write-an-end-to-end-guide-visualizing-gh-aw-metrics-with-prometheus-and-grafana
pr: #614
phase: verification (awaiting re-review of fc63475 (fixes for reviewer's 3 Medium + 1 Low on 57a16e6); human sign-off + clean-cluster run)
checkpoint: Dormant. Wait for reviewer re-review. Do NOT merge without an APPROVED review (pull_request_read get_reviews). If APPROVED: merge_pr then post @executor; Run B = verify merged -> Testing -> Done. Cannot run quickstart/cluster (no docker daemon) - human item.
runs: 8

# Understanding
- Docs/infra only: docs/guides/visualizing-gh-aw-metrics-prometheus-grafana.md, observability/collector/otel-collector.yaml, observability/quickstart.sh.
- Grafana toolkit (#608, branch executor/598-...) NOT on this branch: dashboards, seed-metrics.mjs (port flag, default 9101), smoke-test.mjs. quickstart.sh preflight dies with a clear message if observability/grafana/ is missing.
- Upstream collector-contrib: type=delta_to_cumulative, deprecated alias deltatocumulative.
- quickstart.sh: k3d preferred/kind fallback, cluster gh-aw-quickstart, ctx k3d-<name>/kind-<name>, helm kube-prometheus-stack in monitoring, seeder as Deployment+ServiceMonitor (node:22-alpine, configmap), Grafana import via API with jq (ds var set, overwrite), ngrok with basic-auth creds in ~/.gh-aw-quickstart. --destroy, --no-seed, --no-ngrok.

# Decisions
- Human comments 2026-12-03 18:00/18:05 asked for Mermaid LR diagram (placed under intro, before Prerequisites) and quickstart.sh; both done in c219c45.
- ngrok tunnel uses basic auth since collector has no auth; seeder warning kept (synthetic mixes with real data).
- max_stale 180m remains untested.

# Failed approaches
- Sandbox: docker daemon unavailable, no ngrok/k3d; could only bash -n, shellcheck, --help/--destroy/preflight, and validate the jq transform against real #608 dashboard JSON.

# Run log
- run 3-4: addressed review feedback, --no-import in smoke-test block.
- run 5: verified --no-import exists; asked human to close dup PR #615.
- run 6: added Mermaid architecture diagram + quickstart.sh + guide section; npm test 76/76; pushed.
- run 7: fixed reviewer's 5 findings on c219c45 (collector restart only if ConfigMap 'configured', seeder ServiceMonitor label app=gh-aw-seeder, removed 'gh-aw default' port claim, documented credential exposure, rewrote PR body). Commit 57a16e6; npm test 76/76. push_to_pull_request_branch needs repo=eedorenko/agentic-factory-v2.
- run 8: fixed 57a16e6 findings: STATE_DIR=$STATE_ROOT/$CLUSTER (per-cluster pid/creds, destroy scoped), retention 7d->30d, guide:34 wording. Commit fc63475; npm test 76/76, bash -n+shellcheck clean.
