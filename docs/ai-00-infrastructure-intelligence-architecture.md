# AI-00 — AI Infrastructure Intelligence Architecture

- **Status:** Planning (not started in product code)
- **Predecessor:** MCP Operational Intelligence — **closed** at baseline `aa8cca2` (13 tools / 20 kinds)
- **Worktree:** use `../biebie-kube-ai00` on branch `ai-00-infrastructure-intelligence` so release-validation `master` stays clean

## Scope (draft)

Define the next architecture track for AI-assisted cluster investigation **inside** Biebie Kube (distinct from read-only MCP grants):

- How in-app “Ask AI” and future agents consume **scrubbed context** already produced for MCP/export paths
- Boundaries vs MCP observe-only contract (no widening grants by default)
- Evidence requirements (no ungrounded root-cause claims)
- Integration with [`product-strategy.md`](./product-strategy.md) pillar C

## Non-goals (AI-00)

- No new MCP tools or resource kinds
- No OI-07 assisted-operations execution through MCP
- No changes to `biebie-protocol` wire format unless separately approved

## References

- [`mcp-assisted-operations-design.md`](./mcp-assisted-operations-design.md) — future assisted ops (not AI-00)
- [`mcp-release-readiness.md`](./mcp-release-readiness.md) — frozen MCP release evidence