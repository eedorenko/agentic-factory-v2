# State

issue: #591
branch: executor/591-executor-587-test-verify-durable-mode-after-gh-aw-78853-fix (not present locally; no open PR)
pr: none (fallback issue #594 closed not_planned 2026-11-27, patch no longer pending)
phase: blocked
checkpoint: wait for @eedorenko to choose: (1) apply prompt change manually + gh aw compile, (2) allow-protected-files / alternative delivery so executor can re-create the PR, or (3) close #591. Do not re-create the fallback issue without that decision; it expired once.
runs: 4

# Understanding

#591 = Executor Durable branch-collision failure for #587 (PR #590 already merged, deliverable done). Architect decision: prompt-only fix in "Branch And PR Rules" of .github/workflows/executor.md (~line 499) and executor-durable.md (~line 398): check list_pull_requests; if open PR exists use push_to_pull_request_branch, never create_pull_request. Lock files store only body_hash (runtime-import), recomputed by python reimplementation; gh aw compile unavailable (Go 1.27.3 not downloadable). Workflow files are protected, so create_pull_request falls back to an issue.

# Decisions

- recreate-ref and disabling preserve-branch-name rejected by architect.

# Failed approaches

- Building external/gh-aw compiler: needs Go 1.27.3; network blocked.
- create_pull_request with protected workflow files -> fallback issue #594, expired.

# Run log

- run 3: implemented fix, fallback issue #594.
- run 4 (2026-12-08): read orchestrator escalation; fix still absent from main; posted status, waiting on owner.
