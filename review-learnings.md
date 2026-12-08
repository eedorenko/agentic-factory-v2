# Review learnings (cross-PR)

Organized by topic. PR-specific state lives in comment memory, not here.

## Repository conventions

- Executor PRs: title `[Executor #N] ...`, label `automation`, branch `executor/<issue>-<slug>`.
- Fallback PRs are titled `[fallback] [Executor #N] ...` and duplicate the main PR. Recommend closing them, not merging them.
- Executor fix-ups land as new commits on the same branch. Review only the delta (`git show <sha>`) unless the delta touches code paths that were not reviewed before.
- Test command: `npm test` (`node --test src/**/*.test.js`).
- `observability/` holds collector YAML and `quickstart.sh`. `docs/guides/` holds long-form guides.

## Review heuristics

- `complex` label: Tier 2, submit `COMMENT` and hand final sign-off to a human (per AGENTS.md routing).
- Runnable snippets in docs that target live infrastructure: check for overwrite or destructive flags (for example, a Grafana import without `--no-import`).
- Untested config values that the author flags (for example `max_stale`): treat as non-blocking Medium if the author acknowledges them. Human sign-off still needed.
- Docs-only deltas: verify the claim against the commit patch; re-requesting Copilot is optional.

## Tooling gotchas

- The GitHub MCP integrity filter can block `get_review_comments` content and file reads on PR branches ("lower integrity than approved"). Review bodies and issue comments remain readable. When a thread's content is hidden, record it as unverified rather than assuming it is clean.
- Large MCP results (>20 KB) are saved to a temp file. Parse them with python instead of re-fetching.
- Self-trigger: only comments that contain `@reviewer` re-wake the reviewer. Executor comments without it, such as on closed PRs, are a noop.
- Comment memory can lag the PR head. Always check `pull_request_read` `get` for the current head SHA before deciding anything, and compare it to the last reviewed SHA. Do not trust the checkpoint text alone.

## Known false positives and accepted items

- The quickstart prints the Grafana admin password and Basic-auth header, and passes the ngrok credential on argv. This is documented as evaluation-only (guide:57). Do not re-flag it as new.
