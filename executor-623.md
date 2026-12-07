# State

issue: #623 (fallback PR for #608 / issue #598)
phase: closed
checkpoint: None. #623 was closed unmerged by @eedorenko on 2026-12-07. Work continues on #608 / executor-598.md.
runs: 2

# Understanding

- Fallback PRs are created when push_to_pull_request_branch is non-fast-forward; check `git diff origin/<pr-branch> HEAD` first. If empty, the fallback is redundant.
- Reviewer cannot read fallback PR content (integrity filter).

# Run log

- Run 1: verified fallback is a no-op vs #608.
- Run 2: triggered by owner's close comment; acknowledged, no action. This file can be deleted.
