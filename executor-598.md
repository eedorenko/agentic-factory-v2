# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics
pr: #608 (title "[Executor #598] ..." so the push tool accepts it)
phase: implementation done, awaiting human compile + k3d check + sign-off
checkpoint: WAITING for owner to run `go build ./... && go test ./pkg/cli/observability/ ./pkg/cli/ -run 'Observability|Command' ` in contrib/gh-aw and paste failures; then fix. If the owner reports compile errors, fix them first (most likely spots: pkg/cli/observability/yaml.go (yaml.v3 Node API), schema.go (santhosh-tekuri v6 ValidationError causes/Error() text), pkg/cli/observability_command.go (cobra help/flag-error wiring), linters like testifylint/perfsprint). Pushed commit b972a76b via safe-output (run 39).
runs: 39

# Understanding

- Owner chose option (b) at 18:12 (run 39): delete Node prototype now, Go uncompiled, verify later.
- Delivered (all under contrib/gh-aw): pkg/cli/observability/{value,templates,yaml,definitions,schema,dashboards,render,grafana_client,commands}.go + tests {definitions,generate,commands,spec}_test.go; observability/grafana/embed.go (go:embed definitions+schemas, imported as github.com/github/gh-aw/observability/grafana); pkg/cli/observability_command.go (+_test.go, tests need real cobra); cmd/gh-aw/main.go registers cli.NewObservabilityCommand() as obsCmd in group "analysis". Deleted all MJS except seed-metrics.mjs and smoke-test.mjs (rewritten standalone, zero deps). package.json test glob is now src only. Spec 8.6/10/change log/abstract and READMEs updated.
- Verification harness (NOT committed): /tmp/gh-aw/agent/chk with stub replaces (yaml via PyYAML, jsonschema via python-jsonschema, minimal testify, no cobra). Result: all library tests pass EXCEPT TestParseYAMLRejectsUnsafeInput (harness yaml shim cannot reject anchors/tags/dups; real yaml.v3 path unverified). Generate() output is byte-identical to committed golden (7 dashboards + alerts). Unverified against real libs: yaml.go, schema.go, observability_command.go, observability_command_test.go.
- Spec test matrix titles were rewritten to Go test names (spec_test.go normalises CamelCase vs spec text).
- push_to_pull_request_branch needs repo=eedorenko/agentic-factory-v2 and PR title starting "[Executor".
- Runner: Go 1.26.11 only; go.mod needs 1.27.4; proxy TLS blocked. Do not bypass.

# Plan

1. done relocation, Go port, tests, cleanup. 2. Owner: compile + go test + k3d smoke (node contrib/gh-aw/observability/grafana/tools/smoke-test.mjs or `gh aw observability dashboards import --verify`) + sign-off. 3. Merge only with a real APPROVED review or explicit owner "approved, merge" (merge_pr, then verify next run).

# Decisions

- Embedding lives in observability/grafana/embed.go so definitions/schemas are not duplicated (spec 8.6 updated).
- obj ordered JSON + jsNumber to keep goldens byte-identical to the old JS output.

# Failed approaches

- go build in contrib/gh-aw: toolchain 1.27.4 download blocked (TLS). Do not retry.

# Run log

- Run 39: Go port + tests + MJS deletion + docs; pushed b972a76b.
- Run 38: relocation pushed; asked owner about Go toolchain.
- Run 37: dormant status after reviewer clarification.
