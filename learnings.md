# Learnings

- Runner has Go 1.26 vs repo 1.27.4; toolchain download blocked, so only gofmt works. Owner runs go build/test locally.
- Merge flow: merge_pr buffers; confirm MERGED via pull_request_read on the next run, then update_project Testing then Done.
- Protected files (package.json, workflows) block auto PR creation and push; a fallback issue is created.
- Reviewer will not APPROVE complex-labelled issues; owner comment "approved, merge" is the gate.
- #598 closed out: after merge_pr, Run B verified MERGED, then update_project Testing then Done; post-merge validation without Go = npm test + gofmt -l + json parse of generated dashboards.
- Orchestrator (.github/workflows/orchestrator.md): lock file imports prompt body at runtime (`author_file`), so body edits need no recompile; frontmatter edits (perms, tools, ledgers) do. Orchestrator has contents: read and cannot write repo files or open PRs. Actions workflow-run reads need the `actions` toolset (not enabled there).
- Lock names for list_workflow_runs: <agent>.lock.yml (triager, executor, reviewer, architect, orchestrator).
- push_to_pull_request_branch needs `repo: eedorenko/agentic-factory-v2` plus pull_request_number (target '*'). Fallback PR commits can be cherry-picked from remote-tracking refs onto the canonical branch.
- #639 closed out: Run B = confirm MERGED via pull_request_read, npm test + check README badges on origin/main, then update_project Testing and Done.
- node:http handlers: always guard `new URL(req.url, base)` with try/catch (e.g. `//[/` throws and crashes the server). Test malformed targets with raw net sockets, since http.request normalizes paths.
- resolvePort-style env parsing: Number.parseInt truncates '0.5' to 0 (binds random port). Validate whole string with /^\d+$/ and 1-65535, else default. Reviewer (#665) flagged this; test bad values like '0.5','1e3','80abc','0'.
