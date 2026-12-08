# Learnings

- Runner has Go 1.26 vs repo 1.27.4; toolchain download blocked, so only gofmt works. Owner runs go build/test locally.
- Merge flow: merge_pr buffers; confirm MERGED via pull_request_read on the next run, then update_project Testing then Done.
- Protected files (package.json, workflows) block auto PR creation and push; a fallback issue is created.
- Reviewer will not APPROVE complex-labelled issues; owner comment "approved, merge" is the gate.
- #598 closed out: after merge_pr, Run B verified MERGED, then update_project Testing then Done; post-merge validation without Go = npm test + gofmt -l + json parse of generated dashboards.
- Orchestrator (.github/workflows/orchestrator.md): lock file imports prompt body at runtime (`author_file`), so body edits need no recompile; frontmatter edits (perms, tools, ledgers) do. Orchestrator has contents: read and cannot write repo files or open PRs. Actions workflow-run reads need the `actions` toolset (not enabled there).
- Lock names for list_workflow_runs: <agent>.lock.yml (triager, executor, reviewer, architect, orchestrator).
- Azure OTLP (#630): runner has no Azure access; docs tasks about it can't verify ingestion, note that in the PR. Tests: `node --test 'src/**/*.test.js'` (76 pass).
