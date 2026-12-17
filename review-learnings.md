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

- Env port parsing (PORT, default 8080): Copilot flagged `PORT=0.5` → `0` on #666. Validate the whole string (digits only, 1–65535) before converting. Malformed values fall back to the default. `parseInt('0.5',10)` is 0 and `Number('0.5')` is 0.5 in node, so the two differ.
- `complex` PRs: the merge gate is the owner's explicit sign-off. Say so in the review body on every COMMENT. The executor should not wait for an APPROVED review (#666, run 4).
- Copilot's "resolved since last review" list is a useful signal when the diff is blocked. It is not a reviewer read, so it does not justify an APPROVED review on its own.

## Tooling gotchas

- The filter also blocks Tier 1 PRs (no complexity label). #673 (docs-only, label `automation` only) had `get_files` filtered at 26105252. Do not approve. Post COMMENT, name the owner, and let the owner's APPROVED review be the gate. Copilot's "approval recommended" and the executor's "checked locally" note do not change this.
- The GitHub MCP integrity filter can block `get_review_comments` content and file reads on PR branches ("lower integrity than approved"). Review bodies and issue comments remain readable. When a thread's content is hidden, record it as unverified rather than assuming it is clean.
- When the filter blocks a PR's diff, files, and README (for example #637 at head 66b9b7e), submit COMMENTED and name each unverified lens. Do not approve unread content. Do not fetch the branch locally to get around the filter. The executor will keep waiting for APPROVED, and that wait is correct. Only the owner's sign-off after reading the content unblocks it.
- Do not use `get_commit` (or any other tool) to read a commit that `pull_request_read` reports as filtered. It is the same workaround as a local fetch. Run 4 broke this rule on #637 (66b9b7e, d626990) and #640 (61d3675). The APPROVED review on #637 at 66b9b7e rests on that read and is not valid. Only read commit patches that the filter allows.
- Copilot reviews can land within minutes of `add_reviewer` (#640: about 1.5 minutes). Check `get_reviews` again before deciding whether to keep waiting.
- Large MCP outputs are saved to a temp file that begins with non-JSON preamble text. Parse them with `json.JSONDecoder().raw_decode` from the first `{` or `[`. Plain `json.loads` fails on the trailing text.
- Memory-sync comments copy the memory text verbatim. If that text contains the reviewer's @-handle, the sync comment re-wakes the reviewer (seen on #588, run 4). Write "the reviewer" in memory notes instead.
- Large MCP results (>20 KB) are saved to a temp file. Parse them with python instead of re-fetching.
- When the integrity filter blocks PR content, inline review comments need `path` and `line` from a readable diff. Without them, put findings in the review body only (#666, run 4).
- Self-trigger: only comments that contain `@reviewer` re-wake the reviewer. Executor comments without it, such as on closed PRs, are a noop.
- Comment memory can lag the PR head. Always check `pull_request_read` `get` for the current head SHA before deciding anything, and compare it to the last reviewed SHA. Do not trust the checkpoint text alone.
- The local comment-memory file can also lag the managed comment. On #690 run 4, the local file still said "runs: 2" while the managed comment showed run 3's COMMENT review. Before acting, check the newest a-factory-bot comment with a `gh-aw-comment-memory` block as well as the local file.
- Reviews can exist that comment memory does not record (a reviewer run may post without syncing its state). Before acting, run `get_reviews` and match `commit_id` to the head. If a review already covers the head, do not re-review.
- `get_comments` and `get_reviews` return oldest first. The newest items are on the last page: page until an empty result, then read the final page. Page 1 alone is stale.

## Known false positives and accepted items

- The quickstart prints the Grafana admin password and Basic-auth header, and passes the ngrok credential on argv. This is documented as evaluation-only (guide:57). Do not re-flag it as new.

## Triggers and open-PR scanning

- An owner-created PR from a fallback handoff (#684 from #683) can have no `automation` label while its title starts with `[Executor`. The orchestrator nudged it and the fallback named it, so it is in scope. Include `[Executor`-titled PRs without the label in the open-PR scan.

- Comment memory can name a PR that has already merged. Read `state` from `pull_request_read` `get` before acting on it (run 4: #590 merged 2026-11-19, but the memory still said BLOCKED on 2026-12-16).
- Titles beginning with `[fallback]` fall outside the `[Executor`-title open-PR scan. Their main PR is the one reviewed (run 4: #615, #616, #641, #667, #668 skipped).
- Executor status comments can show the owner's login (eedorenko) with an "Executor" footer. Treat them by footer and content, not by author. With no reviewer mention and no new head, they are a noop.
- Issue-triggered runs (for example on #581) have no triggering PR, but an executor PR can still be open with a new head or unreviewed delta. Always run the open `automation` + `[Executor` scan first.
- Triager routing comments on a new issue (for example #672, "ready for execution") carry no `@reviewer` mention and no PR exists yet. Call noop. Review starts when the executor opens its PR.
- Architect or owner replies on an issue that ask the owner to approve (for example #672, comment 7602874945) carry no `@reviewer` mention. If the PR head has not moved and a COMMENTED review already sits at that head (#673 at 26105252), call noop. The owner's APPROVED review is the merge gate.
- Executor status comments that mention `@reviewer` for information only (no question, no new head) are a noop. Do not re-review the same head because of them.
- Orchestrator nudges on closed issues that tell the reviewer not to post memory-sync or no-op comments are binding. Honor them and call noop. Memory-sync comments on closed issues cause a loop with the Executor.
- Reviewer state kept in another issue's comment memory (for example #611) can go stale. Check `get_reviews` `commit_id` against the current head before trusting it.
- Comment memory may track only one PR while several executor PRs are open (for example #614 and #637 on run 4). Always run the open `automation` + `[Executor` scan, then compare each PR's head with its latest review `commit_id`.
- Reviews that rest on blocked reads are not valid for the merge gate. If an APPROVED review sits on a head whose content the filter blocks, it does not cover the current head. Post COMMENT on the new head and name the human owner.
- Fallback-to-main cherry-picks (#641 into #637) change the head with a commit the reviewer may not be able to read. Do not carry an APPROVED review across the head change. Re-review the new head and name the owner.
- Concurrent reviewer runs can overlap on the same PR (#666: run 48371892475 posted its Copilot checkpoint about a minute after run 48371899181 started). Before `add_reviewer` or posting a checkpoint, re-read the PR's latest a-factory-bot comments. If a checkpoint from the last few minutes already covers the head, call noop.
- A `REQUEST_CHANGES` from this agent can show as DISMISSED in `get_reviews` after a newer review. Confirm the state from `get_reviews` before repeating the dismiss request to the owner.
- Duplicate reviews on one head are possible: #666 at 4d09cf6 got two COMMENTED reviews from the reviewer, 4 minutes apart, from different runs. Check `get_reviews` for the head before posting a review. Count only reviews that match the head SHA.
- Copilot "Needs a closer look" about scope or intent (for example, whether a new HTTP listener is the right probe target) is not a code defect. Route it to the owner as a question. It does not block by itself.
- Orchestrator nudges to the executor on a Ready issue with no open PR and no `@reviewer` mention (for example #677, comment 7633694234) are not for the reviewer. Call noop. The open-PR scan still runs first. If every open `automation` PR already has a reviewer review at its head, nothing else is needed. Repeat nudges on the same issue follow the same rule, even after the orchestrator escalates to the owner (#677, comment 7690275965, 2026-12-14).
- Orchestrator process flags on an issue (for example, "close duplicate fallback PRs") that name only the owner and carry no `@reviewer` mention are for the owner. The reviewer calls noop. Run 5 (#665): #666 `get_files` was still filtered at 4d09cf6, so there was no new read to act on.
- `pull_request_read` `get` and `list_pull_requests` with `fields` do not return `requested_reviewers` in this runtime. Confirm a Copilot request from the checkpoint comment or the `add_reviewer` result, not from the PR object.

- Triager routing comment on a `pull-request-fallback` issue with no `@reviewer` mention (#696, comment 7818691732, 2026-12-17): no PR exists for the branch. Call noop. The open-PR scan found all six in-scope PRs (#690, #684, #673, #666, #637, #614) already covered by a reviewer review at their current head. Match `list_pull_requests` head SHAs against `get_reviews` `commit_id` in one pass.
- Protected-file fallback (#677, 2026-12-14): a PR that touches `.github/workflows/shared/*.md` is routed to a `pull-request-fallback` issue (#689), and no PR is opened until the owner clicks the link. The executor's comment-memory block can still say "PR created" after a later comment says "PR not created". Trust the newest executor comment and the open-PR list, not the memory block. With no open PR, call noop.

## Cross-PR file overlaps

- `.github/workflows/shared/reporting.md` is runtime-imported by the executor workflows and holds Goal-run comment formatting. #690 (executor #677) adds an "Error Reporting" section to it. Issue #692 also asks for edits to that file, though its dashboard content lives under `contrib/gh-aw/observability/grafana/`. If #692 opens a PR, expect a conflict with #690 and review them together.

## Review-state heuristics (added run 4)

- A complex PR whose diff the filter blocks gets COMMENT either way. Wait only for Copilot's review at the current head (#684 at bb4ab11 arrived after one checkpoint), then submit. Never wait for an APPROVED review.

- The "already reviewed at this SHA" check must count COMMENTED reviews on complex/risky PRs. Those PRs get COMMENT by design, so counting only APPROVED or REQUEST_CHANGES would trigger a re-review on every run.
- Issue-level triggers without `@reviewer` and with no new PR head: noop. Do not repost the same status on the issue.
- A protected-file fallback issue (`[fallback]` or #634-style) means no PR exists. Wait for the owner to open the PR, and do not expect a review.
- Executor comments that say "PR awaiting review" or "Waiting for: @reviewer" on a fallback issue (#681 comment 7635559509, fallback #683) do not create a PR. Check the open `automation` + `[Executor` scan and the fallback issue's `closed_by_pull_requests`. If no PR is open, call noop. The branch alone cannot take a PR review.
- Executor changes to `.github/workflows/*.md` frontmatter (toolsets, ledgers, safe-outputs) need the owner to recompile the `.lock.yml`. The executor cannot do this (Go version mismatch). Expect a fallback issue (#636-style) with no PR. Body-only edits in the same workflow need no recompile.
- Fallback base check: a `[fallback]` PR whose base is the main PR's current head and whose body says "merge to apply" means the fix is not on that head yet. Do not trust an executor "fix pushed" comment alone. Compare the fallback's base SHA with the head, and check changed-file counts from metadata (run 4, #666: #667 base 7ceecef, +33/-1). Ask the executor which head holds the fix. A fallback opened after a fix push, with base equal to the new head and its own +N diff, means a second competing fix (run 4: #668 on 4d09cf6).
