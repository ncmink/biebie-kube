# Performance baseline (Phase 0 / MCP)

Record environment before comparing optimizations.

## Environment fields

| Field | Example |
| --- | --- |
| Date | 2026-11-26 |
| Git HEAD | `748a3cbc` |
| Build | `wails3 package` production, or `wails3 dev` |
| OS | darwin arm64 |
| Hardware | Apple M-series, 16 GB RAM |
| Dataset | N pods across M namespaces (describe your lab) |

## Commands

```sh
# Backend tests (full tree)
GOMODCACHE="$HOME/go/pkg/mod" go test ./...

# Race on hot paths
go test -race ./internal/kube/... ./internal/cluster/... ./internal/resources/... ./internal/mcp/...

# Frontend
npm --prefix frontend run build

# Table micro-benchmarks (already in repo)
go test -bench=BenchmarkPage -benchmem ./internal/resources/...
```

## Startup and RSS (manual)

1. Quit Biebie Kube.
2. Cold start: launch production app from Finder or `open bin/BiebieKube.app` after `wails3 task darwin:package`.
3. Note time until cluster list is interactive (stopwatch).
4. Connect one cluster; note time until first resource list paints.
5. Sample RSS once stable:

```sh
# macOS — replace PID with the app process
ps -o rss= -p <pid>
```

Repeat with 3–5 warm launches after the first. Report p50 / p95 informally until `IW-00` fixtures automate this.

## MCP slice

When MCP is enabled, repeat connect + `list_resources` through the helper after grant creation; record helper round-trip p95 separately from UI startup.