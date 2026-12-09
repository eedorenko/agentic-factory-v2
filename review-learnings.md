# Review learnings (cross-PR)

Organized by topic. PR-specific state lives in comment memory, not here.

## Repository conventions

- Executor PRs: title `[Executor #N] ...`, label `automation`, branch `executor/<issue>-<slug>`.
- Fallback PRs are titled `[fallback] [Executor #N] ...` and duplicate the main PR. Recommend closing them, not merging them.
- A fallback PR can later be cherry-picked onto the main PR branch (#641 into #637, head `72ece34`). Decide on the current head SHA, not on the title or the fallback PR.
- Review-branch PRs titled `[review] [Executor #N] ...` (for example #617) carry the `needs-review` label, not `automation`. They fall outside the reviewer's open-PR filter. Treat them as duplicates of the main PR and skip them.
- Executor fix-ups land as new commits on the same branch. Review only the delta (`git show <sha>`) unless the delta touches code paths that were not reviewed before.
- Test command: `npm test` (`node --test src/**/*.test.js`).
- `observability/` holds collector YAML and `quickstart.sh`. `docs/guides/` holds long-form guides.

## Review heuristics

- `complex` label: Tier 2, submit `COMMENT` and hand final sign-off to a human (per AGENTS.md routing).
- Runnable snippets in docs that target live infrastructure: check for overwrite or destructive flags (for example, a Grafana import without `--no-import`).
- Untested config values that the author flags (for example `max_stale`): treat as non-blocking Medium if the author acknowledges them. Human sign-off still needed.
- Docs-only deltas: verify the claim against the commit patch, but only through a read the integrity filter allows. Re-requesting Copilot is optional.
- Once the base PR is merged, the local checkout (`main`) holds the code. Verify CLI flags and default paths with grep there, not only through MCP reads.
- Complex PRs: the executor may wait for an `APPROVED` review before merging. It must not. The merge gate is the owner's explicit sign-off. Say so in the review body on every complex PR.

## Tooling gotchas

- The GitHub MCP integrity filter can block `get_review_comments` content and file reads on PR branches ("lower integrity than approved"). Review bodies and issue comments remain readable. When a thread's content is hidden, record it as unverified rather than assuming it is clean.
- When the filter blocks a PR's diff, files, and README (for example #637 at head 66b9b7e), submit COMMENTED and name each unverified lens. Do not approve unread content. Do not fetch the branch locally to get around the filter. The executor will keep waiting for APPROVED, and that wait is correct. Only the owner's sign-off after reading the content unblocks it.
- Do not use `get_commit` (or any other tool) to read a commit that `pull_request_read` reports as filtered. It is the same workaround as a local fetch. Run 4 broke this rule on #637 (66b9b7e, d626990) and #640 (61d3675). The APPROVED review on #637 at 66b9b7e rests on that read and is not valid. Only read commit patches that the filter allows.
- Copilot reviews can land within minutes of `add_reviewer` (#640: about 1.5 minutes). Check `get_reviews` again before deciding whether to keep waiting.
- Memory-sync comments copy the memory text verbatim. If that text contains the reviewer's @-handle, the sync comment re-wakes the reviewer (seen on #588, run 4). Write "the reviewer" in memory notes instead.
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
- Orchestrator nudges on closed issues that tell the reviewer not to post memory-sync or no-op comments are binding. Honor them and call noop. Memory-sync comments on closed issues cause a loop with the Executor.
- Reviewer state kept in another issue's comment memory (for example #611) can go stale. Check `get_reviews` `commit_id` against the current head before trusting it.
- Comment memory may track only one PR while several executor PRs are open (for example #614 and #637 on run 4). Always run the open `automation` + `[Executor` scan, then compare each PR's head with its latest review `commit_id`.
- A PR's `updated_at` can move from a comment-memory sync with no new head. Check the head with `pull_request_read` `get` before deciding anything.
- An executor status comment that cites the reviewer in backticks, to point at an earlier comment, is informational. It is not a request. Noop.
- When an earlier APPROVED review turns out to rest on a blocked read, post a correction on the issue. It should name the head the approval covers, the read path problem, and the owner action. Do not change the PR verdict on a merged PR.
- Reviews that rest on blocked reads are not valid for the merge gate. If an APPROVED review sits on a head whose content the filter blocks, it does not cover the current head. Post COMMENT on the new head and name the human owner.

## Review-state heuristics (added run 4)

- The "already reviewed at this SHA" check must count COMMENTED reviews on complex/risky PRs. Those PRs get COMMENT by design, so counting only APPROVED or REQUEST_CHANGES would trigger a re-review on every run.
- Issue-level triggers without `@reviewer` and with no new PR head: noop. Do not repost the same status on the issue.
- A protected-file fallback issue (`[fallback]` or #634-style) means no PR exists. Wait for the owner to open the PR, and do not expect a review.
- Executor changes to `.github/workflows/*.md` frontmatter (toolsets, ledgers, safe-outputs) need the owner to recompile the `.lock.yml`. The executor cannot do this (Go version mismatch). Expect a fallback issue (#636-style) with no PR. Body-only edits in the same workflow need no recompile.
