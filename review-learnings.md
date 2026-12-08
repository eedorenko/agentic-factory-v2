# Review learnings (cross-PR)

Organized by topic. PR-specific state lives in comment memory, not here.

## Repository conventions

- Executor PRs: title `[Executor #N] ...`, label `automation`, branch `executor/<issue>-<slug>`.
- Fallback PRs are titled `[fallback] [Executor #N] ...` and duplicate the main PR. Recommend closing them, not merging them.
- Review-branch PRs titled `[review] [Executor #N] ...` (for example #617) carry the `needs-review` label, not `automation`. They fall outside the reviewer's open-PR filter. Treat them as duplicates of the main PR and skip them.
- Executor fix-ups land as new commits on the same branch. Review only the delta (`git show <sha>`) unless the delta touches code paths that were not reviewed before.
- Test command: `npm test` (`node --test src/**/*.test.js`).
- `observability/` holds collector YAML and `quickstart.sh`. `docs/guides/` holds long-form guides.

## Review heuristics

- `complex` label: Tier 2, submit `COMMENT` and hand final sign-off to a human (per AGENTS.md routing).
- Runnable snippets in docs that target live infrastructure: check for overwrite or destructive flags (for example, a Grafana import without `--no-import`).
- Untested config values that the author flags (for example `max_stale`): treat as non-blocking Medium if the author acknowledges them. Human sign-off still needed.
- Docs-only deltas: verify the claim against the commit patch; re-requesting Copilot is optional.
- Once the base PR is merged, the local checkout (`main`) holds the code. Verify CLI flags and default paths with grep there, not only through MCP reads.
- Complex PRs: the executor may wait for an `APPROVED` review before merging. It must not. The merge gate is the owner's explicit sign-off. Say so in the review body on every complex PR.

## Tooling gotchas

- The GitHub MCP integrity filter can block `get_review_comments` content and file reads on PR branches ("lower integrity than approved"). Review bodies and issue comments remain readable. When a thread's content is hidden, record it as unverified rather than assuming it is clean.
- The filter also blocks `get_files` and `get_file_contents` at a PR's head SHA, even when given the commit SHA directly. One retry per run is enough. Commit metadata and reviews stay readable, and a re-check gives the same result. Do not keep retrying across runs.
- When the filter blocks a PR's diff, files, and README (for example #637 at head 66b9b7e), submit COMMENTED and name each unverified lens. Do not approve unread content. Do not fetch the branch locally to get around the filter. The executor will keep waiting for APPROVED, and that wait is correct. Only the owner's sign-off after reading the content unblocks it.
- Large MCP results (>20 KB) are saved to a temp file. Parse them with python instead of re-fetching.
- Self-trigger: only comments that contain `@reviewer` re-wake the reviewer. Executor comments without it, such as on closed PRs, are a noop.
- Comment memory can lag the PR head. Always check `pull_request_read` `get` for the current head SHA before deciding anything, and compare it to the last reviewed SHA. Do not trust the checkpoint text alone.
- Reviews can exist that comment memory does not record (a reviewer run may post without syncing its state). Before acting, run `get_reviews` and match `commit_id` to the head. If a review already covers the head, do not re-review.
- `get_comments` and `get_reviews` return oldest first. The newest items are on the last page: page until an empty result, then read the final page. Page 1 alone is stale.

## Known false positives and accepted items

- The quickstart prints the Grafana admin password and Basic-auth header, and passes the ngrok credential on argv. This is documented as evaluation-only (guide:57). Do not re-flag it as new.

## Triggers and open-PR scanning

- Issue-triggered runs (for example on #581) have no triggering PR, but an executor PR can still be open with a new head or unreviewed delta. Always run the open `automation` + `[Executor` scan first.
- Executor status comments that mention `@reviewer` for information only (no question, no new head) are a noop. Do not re-review the same head because of them.
- Reviewer state kept in another issue's comment memory (for example #611) can go stale. Check `get_reviews` `commit_id` against the current head before trusting it.

## Review-state heuristics (added run 4)

- The "already reviewed at this SHA" check must count COMMENTED reviews on complex/risky PRs. Those PRs get COMMENT by design, so counting only APPROVED or REQUEST_CHANGES would trigger a re-review on every run.
- Issue-level triggers without `@reviewer` and with no new PR head: noop. Do not repost the same status on the issue.
- A protected-file fallback issue (`[fallback]` or #634-style) means no PR exists. Wait for the owner to open the PR, and do not expect a review.
- Executor changes to `.github/workflows/*.md` frontmatter (toolsets, ledgers, safe-outputs) need the owner to recompile the `.lock.yml`. The executor cannot do this (Go version mismatch). Expect a fallback issue (#636-style) with no PR. Body-only edits in the same workflow need no recompile.
- An APPROVED review binds to its `commit_id`. If the executor pushes a new head after it (for example #637: 66b9b7e approved, d626990 pushed), the approval is stale. Read the new head's commit messages with `get_commit`, then submit COMMENT unless you can read the content. Do not carry the old approval forward.
- The 2-review submission cap per run applies across PRs. When several PRs are open, prioritize the ones with stale or missing reviews. Expect the rest to wait a run.
- A `[Executor` PR with the `complex` label (for example #614) stays COMMENT even after Copilot's findings are addressed. Name the commit that addressed each Copilot finding, and leave sign-off to the owner.
