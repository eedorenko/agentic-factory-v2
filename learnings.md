# Learnings

- Runner has Go 1.26 vs repo 1.27.4; toolchain download blocked, so only gofmt works. Owner runs go build/test locally.
- Merge flow: merge_pr buffers; confirm MERGED via pull_request_read on the next run, then update_project Testing then Done.
- Protected files (package.json, workflows) block auto PR creation and push; a fallback issue is created.
- Reviewer will not APPROVE complex-labelled issues; owner comment "approved, merge" is the gate.
- #598 closed out: after merge_pr, Run B verified MERGED, then update_project Testing then Done; post-merge validation without Go = npm test + gofmt -l + json parse of generated dashboards.
- Orchestrator (.github/workflows/orchestrator.md): lock file imports prompt body at runtime (`author_file`), so body edits need no recompile; frontmatter edits (perms, tools, ledgers) do. Orchestrator has contents: read and cannot write repo files or open PRs. Actions workflow-run reads need the `actions` toolset (not enabled there).
- Lock names for list_workflow_runs: <agent>.lock.yml (triager, executor, reviewer, architect, orchestrator).
- gh-aw stale-lock check: by default only the FRONTMATTER hash is compared (body only if GH_AW_STALE_CHECK_FULL=true). Verify locally with node + external/gh-aw/actions/setup/js/frontmatter_hash_pure.cjs (computeFrontmatterHash/computeBodyHash) against the lock file's `gh-aw-metadata` header. A frontmatter edit without a recompile fails the workflow, so flag it in the PR for the owner.
