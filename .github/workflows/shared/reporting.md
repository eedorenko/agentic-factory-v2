## Report Formatting

When reporting on a Goal run, keep the issue comment concise and evidence based.

Every run comment must include:

- The run URL.
- The current checkpoint or attempted change.
- The evidence gathered this run.
- The branch and PR, if present.
- Whether the goal is complete, still active, or blocked.
- The next intended checkpoint if the goal remains active.

Use this status comment sentinel when updating the durable status comment:

```markdown
<!-- GOAL:STATUS -->
```

Post a new comment after every run even when no code changed. Edit the status
comment in place, but do not use it as a substitute for the per-run comment.
# Tue Oct 20 15:31:04 PDT 2026

## Error Reporting

When a step fails (gate check, tool call, push, merge, validation), never post
a bare message such as "Gate check failed" or "Tool error occurred". Every
error comment must include:

- **Failed step** — which step failed (e.g. `merge_pr`, `push_to_pull_request_branch`,
  `npm test`, gate check).
- **Why** — a brief, concrete explanation: the error text, exit code, or
  condition that was not met. Redact secrets.
- **Next action** — what should happen next and who does it, e.g.
  "re-run with @executor", "check that the token has `contents: write`",
  "@eedorenko please approve the protected-file change".

Use this format:

```markdown
**Error:** <failed step>
**Why:** <brief explanation>
**Next:** <suggested action>
```

If the failure blocks progress, state that the goal is blocked and follow the
Blocked Runs rules. Include `@executor` only when you can retry on your own.
