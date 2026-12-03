# State

issue: #623 (fallback PR for #608 / issue #598)
phase: closed-out as redundant
checkpoint: Nothing to do. Fallback branch tree (01e0030b) is identical to PR #608 head (7950383f); git diff empty. A human should close #623 unmerged. Work continues on #608 / executor-598.md.
runs: 1

# Understanding

- Fallback PRs are created when push_to_pull_request_branch is non-fast-forward; check `git diff origin/<pr-branch> HEAD` first. If empty, the fallback is redundant.
- Reviewer cannot read fallback PR content (integrity filter), so it is blocked by design.

# Run log

- Run 1: verified fallback is a no-op vs #608, commented without @executor.
