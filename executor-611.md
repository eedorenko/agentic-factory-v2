# State

issue: #611 (PR #614)
branch: executor/611-write-an-end-to-end-guide-visualizing-gh-aw-metrics-with-prometheus-and-grafana
pr: #614
phase: verification (run-9 push pending; human clean-cluster run + sign-off; merge needs HUMAN sign-off, not APPROVED review, since complex)
checkpoint: Dormant. Wait for reviewer/human. Do NOT merge without an APPROVED review (pull_request_read get_reviews, state APPROVED). If APPROVED: merge_pr then post @executor; Run B = verify merged -> Testing -> Done. Cannot run quickstart/cluster (no docker daemon in sandbox) - human item.
runs: 10

# Understanding
- Docs/infra only: docs/guides/visualizing-gh-aw-metrics-prometheus-grafana.md, observability/collector/otel-collector.yaml, observability/quickstart.sh.
- Grafana toolkit (#608, branch executor/598-...) NOT on this branch; quickstart preflight dies clearly if observability/grafana/ is missing.
- quickstart.sh: k3d preferred/kind fallback, cluster gh-aw-quickstart, helm kube-prometheus-stack (30d retention, 10Gi PVC), seeder Deployment+ServiceMonitor, Grafana import via API, ngrok basic-auth. State now per cluster in ~/.gh-aw-quickstart/<cluster>/ (pid, .cmd signature, creds). start_bg restarts a process if its cmd signature differs.
- push_to_pull_request_branch needs repo=eedorenko/agentic-factory-v2.

# Decisions
- ngrok basic auth; seeder warning kept; max_stale 180m untested (non-blocking).

# Failed approaches
- Sandbox: no docker/ngrok/k3d; only bash -n, shellcheck, --destroy, npm test.

# Run log
- run 6: Mermaid diagram + quickstart.sh.
- run 7: fixed 5 findings (57a16e6).
- run 8: fixed reviewer's 3 Medium + 1 Low on 57a16e6 (per-cluster state, cmd-signature restart, 30d retention+PVC, guide:34 wording). npm test 76/76, shellcheck ok.
- run 10: re-read reviews (latest COMMENT on 551924d, 0 open findings; Copilot's earlier findings all resolved). No APPROVED review; no code change; stayed dormant. Reviewer recommends closing #615/#616.
- run 9: fixed teardown hint (--cluster) + ngrok authtoken wording; reviewer confirmed fc63475; #616 is a stale fallback PR (47b713e, conflicts) - human should close it.
