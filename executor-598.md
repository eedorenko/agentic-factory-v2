# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics
pr: #608 (b24fa116 rename + bfc728e1 extract, pushed run 54)
phase: verification (both owner CLI changes done; awaiting owner Go run + k3d + sign-off)
checkpoint: dormant. On next trigger: read owner/reviewer feedback on bfc728e1 (extract). If owner reports cobra-level failures (observability_command_test.go not runnable in my harness), fix them. Then merge flow once APPROVED review exists.
runs: 54

# Understanding

- Go code: contrib/gh-aw/pkg/cli/observability/ (commands.go Build/Validate/Import; extract.go Extract + extractor; ordered_json.go parseOrderedJSON; yaml_writer.go marshalYAML; dashboards.go panel decode incl. new `sort` field; render.go; definitions.go; value.go obj/kv/marshalIndent). cobra in pkg/cli/observability_command.go (newObservabilityExtractCommand).
- extract: --from file|dir (dir: dashboards/*.json then *.json), --output dir (else stdout dashboards.yaml), --definitions (slis.yaml copied; factors for link mapping), --force. Literal PromQL targets, explicit at/w/h relative to section start, desc parsed "question [Tier X]\nSLI: ..\nnote". Validates via LoadDefinitions before writing.
- Spec: section 8.6 extract, OBS-045, T-OBS-043..045, layout moved to 8.7, changelog 0.3.0 entry. Schema: panel `sort` {by, desc}.
- OFFLINE TEST HARNESS (works!): /tmp/gh-aw/agent/harness recreated each run: copy pkg/cli/observability + observability/grafana + specs + actions/setup/js/otlp_metrics.cjs + pkg/cli/observability_command_test.go into mod/; stub pkg/constants (CLIExtensionPrefix, FilePermPublic, DirPermPublic) and pkg/logger (New, Printf); stub modules via go.mod replace: yaml.v3 (Node decoder via python3 PyYAML compose script), santhosh-tekuri/jsonschema/v6 (python jsonschema Draft7), testify assert/require (reflect-based). Run: GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local go test ./pkg/cli/observability/. Only known artifact failure: TestDashboardRejects.../variable (python enum msg wording). Cobra layer NOT testable (no cobra stub).
- Runner: Go 1.26.11, proxy blocked, no mod cache.

# Decisions

- Single-file --from with no --output -> stdout (owner's suggestion; default chosen, no answer received).
- slis.yaml copied unchanged from --definitions (cannot invert).
- Added panel `sort` field (needed for derived table round trip); README header already mentioned `sort`.
- Did not commit recompiled lock files.

# Run log

- Run 54 (01:2x): implemented extract + tests (all pass in harness incl. round trip of 7 goldens byte-identical); pushed bfc728e1.
- Run 53: rename generate->build (b24fa116).
- Run 52: reviewer Lows fixed.
