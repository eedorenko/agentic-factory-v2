# Agentic Factory

[![Triager](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/triager.lock.yml/badge.svg)](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/triager.lock.yml)
[![Executor](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/executor.lock.yml/badge.svg)](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/executor.lock.yml)
[![Reviewer](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/reviewer.lock.yml/badge.svg)](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/reviewer.lock.yml)
[![Architect](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/architect.lock.yml/badge.svg)](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/architect.lock.yml)
[![Orchestrator](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/orchestrator.lock.yml/badge.svg)](https://github.com/eedorenko/agentic-factory-v2/actions/workflows/orchestrator.lock.yml)

Copilot-first agentic software factory experiment.

## Goal

Push GitHub Copilot + GitHub Actions as far as possible toward a unified software factory. Find the hard boundaries where frameworks (L3AgenticSystem, ECorp) are genuinely needed.

## Experiments

1. **Dispatch loop** — Issues auto-assigned to Copilot based on labels
2. **Spec / planning** — Copilot proposes plan before coding
3. **Verify** — Independent review via separate workflow
4. **Multi-agent chaining** — Sequential agents on one issue
5. **Self-improving loop** — Analyze closed PRs, update AGENTS.md

## Contributing

- Fork the repository and clone your fork.
- Create a branch for your change (one concern per branch).
- Make your changes and run `npm test` to verify them.
- Commit and push the branch to your fork.
- Open a pull request against `main` describing what changed and why.
