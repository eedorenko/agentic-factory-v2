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

## Health check endpoint

`src/server.js` starts a small `node:http` server (no dependencies) for load balancer probes.

```bash
PORT=8080 node src/server.js   # PORT defaults to 8080
curl -i http://localhost:8080/healthz
# HTTP/1.1 200 OK  {"status":"healthy"}
```

`GET /healthz` returns `200` with `{"status":"healthy"}`; other paths return `404`, other methods on `/healthz` return `405`.
