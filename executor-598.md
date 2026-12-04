# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics
pr: #608 (title "[Executor #598] ..." so the push tool accepts it)
phase: implementation / relocation done, Go rewrite BLOCKED on toolchain
checkpoint: WAITING for owner decision on Go rewrite (see Decisions). Run 38 moved observability/grafana -> contrib/gh-aw/observability/grafana and specs/grafana-dashboards-spec.md -> contrib/gh-aw/specs/ (commit 510d8efd + merge of main), 204 node tests pass at new path, package.json test glob updated. Pushed via safe-output.
runs: 38

# Understanding

- Owner (2026-12-04 17:57/17:59): everything must live in contrib/gh-aw/ (upstream subtree). `gh aw observability dashboards` must be implemented in GO in contrib/gh-aw/pkg/cli/ (Cobra, follow existing command registration in cmd/gh-aw/main.go + pkg/cli). Delete ALL MJS except seed-metrics.mjs and smoke-test.mjs (and their tests, incl. cli.mjs/generate/definitions/templates/schema-lite/yaml-lite/grafana). Keep slis.yaml, dashboards.yaml, schemas, generated JSON, alerts, spec.
- Current layout under contrib/gh-aw/observability/grafana: definitions/{slis,dashboards}.yaml, schemas/, dashboards/*.json, alerts/alerts.rules.yml, tools/*.mjs (+tests). Node reference implementation (cli.mjs etc.) is the behavioral oracle for the Go port; spec sections 8-10 (OBS-*, T-OBS-*) define the command.
- go.mod in contrib/gh-aw requires go 1.27.4, deps available there: goccy/go-yaml, santhosh-tekuri/jsonschema/v6, cobra, gopkg.in/yaml.v3.
- BLOCKER: runner has local Go 1.26.11 only, GOTOOLCHAIN download and proxy.golang.org fail (TLS cert invalid, firewall). Module cache empty, so Go code cannot be compiled/tested here. Do NOT bypass the firewall.
- Paths in README/spec/cli.mjs docs still say `node observability/grafana/tools/cli.mjs` (valid relative to the upstream root, not this repo root); fine because MJS CLI is to be deleted.
- push_to_pull_request_branch needs repo=eedorenko/agentic-factory-v2 and PR title starting "[Executor". Use create/edit tools for files.

# Plan

1. (done) relocate under contrib/gh-aw.
2. (blocked) Go port: pkg/cli/observability_dashboards*.go (+ embed definitions/schemas), register in cmd/gh-aw/main.go, Go tests ported from T-OBS-*; then delete MJS files and update spec/README/package.json.
3. Human k3d check + sign-off, merge flow (merge_pr only with real APPROVED review or explicit owner "approved, merge").

# Decisions

- Did NOT start blind Go code and did NOT delete the Node implementation: deleting the verified implementation before an uncompiled Go port is verified would regress quality. Asked owner to choose: (a) allow Go proxy/toolchain in runner, (b) accept uncompiled Go iterated via CI/owner build output, (c) owner builds locally.

# Failed approaches

- `go build` in contrib/gh-aw: toolchain go1.27.4 download fails; `go get` fails (TLS to proxy.golang.org/gopkg.in).

# Run log

- Run 38: owner redirect (move to contrib/gh-aw, Go rewrite, delete MJS). Relocation pushed; Go port blocked, asked owner.
- Run 37: dormant status after reviewer clarification.
- Run 36: reviewer 0 findings at 6d9a8fca, waiting on owner.
- Run 35: smoke-test http guard fix (22d66e96).
