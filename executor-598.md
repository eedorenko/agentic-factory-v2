# State

issue: #598
branch: executor/598-design-grafana-dashboards-for-gh-aw-otel-metrics
pr: #608 (head b24fa116 + spec wording fix 5a14011b pushed via safe-output, run 54; PR body refreshed)
phase: implementation (owner steering: rename + extract)
checkpoint: implement `extract` (owner comment 2026-12-05 00:07). Rename generate->build is DONE (b24fa116). Next: add `gh aw observability dashboards extract` (--from <dir|file>, --output <dir>), reverse of build; round-trip test build->extract->build identical JSON; start with subset (panel structure, variables, SLI refs; PromQL as literals); document limits in help text; add OBS req + T-OBS test row + checklist row in spec (spec_test enforces ids sequential, matrix test names must exist in test sources); update OBS-033 to include `extract`, tests TestCommandDashboardsProvidesExactly... name, README, changelog.
runs: 54

# Understanding

- Go port in contrib/gh-aw/pkg/cli/observability/ (commands.go: Build/Validate/Import + options; dashboards.go: panel decode/derivation, panelKeys; render.go: Panel->Grafana JSON, Build(); definitions.go: Definitions/SLI/Panel model; value.go: ordered obj/kv/marshalIndent/jsNumber; yaml.go parseYAML->obj; schema.go; templates.go expand()), cobra in pkg/cli/observability_command.go, registered cmd/gh-aw/main.go. Embedded defs via observability/grafana/embed.go; golden output in observability/grafana/{dashboards,alerts}.
- Golden JSON features used: panel keys id,type,title,description("question [Tier X]\nSLI: ..\nnote"),datasource,gridPos,targets{refId,expr,legendFormat,instant,range,format},fieldConfig{defaults{unit,noValue,color,thresholds,links,decimals,mappings,min,max,custom},overrides},options,transformations; templating list (ds + query vars + textbox vars); 1 collapsed row in one dashboard; tags prefixed ["gh-aw","otel"].
- Extract design idea: dashboards.yaml via ordered JSON reader + YAML writer (yaml.v3 Node encoder preferred over hand-rolled); panels emitted with `targets` (literal PromQL; legendFormat "__auto" -> omit), viz->viz, gridPos->at/w/h, unit/decimals/min/max/thresholds->fields, links via factor/actions mapping, overrides/transformations/mappings pass-through, description -> question/note/tier/slis parse. Round trip: build output must equal original only if extract preserves every default; need panel field `sort` not in schema (table sortBy comes from derived tables) -> either pass-through new field or accept lossy. slis.yaml: extract cannot invert SLI templates; emit SLI refs only / keep slis from --definitions or embedded.
- Deleted prototype helper files (ordered_json.go, yaml_writer.go) were drafted then removed; redraft when implementing.
- Runner: Go 1.26.11 vs repo 1.27.4; toolchain download and module proxy blocked; no module cache -> cannot compile/test Go; only gofmt. Owner runs go test locally (Go 1.24.4 darwin).
- Reviewer: Lows closed; not approving while `complex` label + k3d check + owner sign-off pending. Owner reports go build + observability tests pass at 0515274c; fce1802a/c60c8f36 (exit-2 via Args: cobra.ArbitraryArgs) not yet confirmed by owner.

# Decisions

- Did not commit recompiled lock files.
- Rename: Go `Definitions.Generate`->`Build`, `observability.Generate/GenerateOptions`->`Build/BuildOptions`, test funcs TestGenerate*->TestBuild*, generate_test.go->build_test.go, spec matrix names updated; changelog line added under 0.3.0.
- Did not start extract in run 53 (no compile ability; large, needs careful design) - split into its own checkpoint.

# Failed approaches

- go build/vet in contrib/gh-aw: toolchain download blocked.

# Run log

- Run 54 (01:30): reviewer on b24fa116: Medium PR body + 2 Low spec lines (generate->build). Fixed all (5a14011b, body replaced). extract still pending (needs owner go-ahead on compile limits; next checkpoint).
- Run 53 (00:13): owner asked rename generate->build + new extract. Did rename (b24fa116, pushed). extract deferred to next run.
- Run 52 (23:55): fixed reviewer Lows (exit 2 via parent root; PR body path).
- Run 51 (23:45): owner pasted go build/test OK. Rewrote PR body.
- Run 50/49/48: dormant, reviewer acks.
