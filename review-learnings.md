# Review learnings: eedorenko/agentic-factory-v2

## Factory workflow
- In-scope PRs: label `automation`, title starts with `[Executor #N]`, branch `executor/<issue>-...`.
- Out of scope and do-not-merge: `[fallback] [Executor ...]` and `[review] ...` PRs. Recommend closing them, not merging in place of the primary PR.
- Before re-reviewing, check `get_reviews` for an `a-factory-bot` review at the current head SHA. If one exists and nothing new arrived, call noop.
- Copilot review: call the `add_reviewer` tool with `copilot`, then post an `@reviewer` waiting comment. Copilot's reviews come from `copilot-pull-request-reviewer[bot]`.
- Anti-loop: a-factory-bot comments without `@reviewer` must not trigger action. Our own status comments can wake us, so noop.
- Complex PRs: COMMENT plus human sign-off. Risky PRs: never APPROVE without sign-off.
- Merge gate: #608 merged without an APPROVED review from a-factory-bot. Watch for this pattern.

## Access quirks
- The MCP `get_diff` / PR diff can be blocked by integrity policy. Read the diff from the local checkout (`git diff base...head`) instead.
- Large `get_reviews` / `get_comments` output is saved to a file. Parse it with python.

## Repo conventions (observability guide, quickstart)
- `npm test` runs `node --test src/**/*.test.js` (76 tests at the time of review). It does not check dashboards.
- Shell scripts: check with `bash -n` and `shellcheck`. The sandbox has no docker, so cluster scripts are never run end to end here.
- Verified gh-aw OTel facts: metric names `gh_aw.job.duration` and `gen_ai.client.token.usage`; cache token types `input_cache_read` / `input_cache_write`; OTLP path `/v1/(signal)`; default protocol http/json; `GH_AW_OTEL_METRICS` literal `"true"` gate.
- `gen_ai.invoke_agent.duration` is not emitted by gh-aw code (spec only).
- Processor canonical type is `delta_to_cumulative`. `deltatocumulative` is a deprecated alias.

## Recurring executor mistakes
- Docs claim the script validates something it does not (for example, the ngrok authtoken is checked up front).
- Smoke-test examples without `--no-import` overwrite live Grafana dashboards.
- Cleanup selectors that don't match resource labels (ServiceMonitor `release:` vs `app=`).
- `2>&1 || true` masks errors.
- Credentials passed on argv (ngrok `--basic-auth`) or printed to stdout.
- Global state directories shared across clusters.
- Docs citing unverifiable issue evidence (#609 "accepted" claim).
- Sections that reference a toolkit on an unmerged branch (#608) and are presented as runnable.
