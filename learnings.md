# Learnings

- Runner has Go 1.26 vs repo 1.27.4; toolchain download blocked, so only gofmt works. Owner runs go build/test locally.
- Merge flow: merge_pr buffers; confirm MERGED via pull_request_read on the next run, then update_project Testing then Done.
- Protected files (package.json, workflows) block auto PR creation and push; a fallback issue is created.
- Reviewer will not APPROVE complex-labelled issues; owner comment "approved, merge" is the gate.
- gh-aw toolkit (#608) merged into main under contrib/gh-aw/observability/grafana/ (Go CLI `gh aw observability dashboards build|import|validate`, YAML definitions), not observability/grafana/. Merge origin/main into long-lived PR branches before final review to catch stale cross-PR wording.
- Working tree may show modified .github/workflows/*; `git checkout -- .github/workflows` before committing so they are not pushed.
