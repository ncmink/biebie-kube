# MCP external smoke validation

Reusable operator procedure for Streamable HTTP (or local bridge via helper). **Does not** substitute Grok connector validation. **Do not** mutate shared development clusters.

## Prerequisites

- Biebie Kube desktop running with Agent Access enabled.
- Disposable grant (short TTL) with only required permissions.
- Remote publication when testing HTTPS (`rmcp_` bearer), or local `--grant` for stdio.
- Endpoint base URL (e.g. `https://kube-mcp.example.net/mcp`).

## Credential handling

- Read bearer from a file or secret store: `export BBK_MCP_BEARER="$(tr -d '\n' < /path/to/bearer.secret)"`.
- **Never** pass the bearer on the command line where `ps` can see it.
- **Never** paste bearer values into reports or commit logs.
- Sanitized JSON outputs may be saved; redact `clusterId` / names if sharing externally.

## Automated harness (SDK)

From `biebie-kube`:

```bash
cd internal/mcp/httptransport
go test -count=1 -run TestSDKToolsListAndCall -v
```

For a live endpoint, mirror `httptransport/sdk_test.go`: `StreamableClientTransport` with `Authorization: Bearer`, `Cache-Control: no-store`, then `tools/list` and `tools/call` for each tool.

Optional env-driven check (add in CI later):

| Variable | Purpose |
|----------|---------|
| `BBK_MCP_URL` | Full Streamable HTTP URL |
| `BBK_MCP_BEARER_FILE` | Path to one-line bearer |
| `BBK_MCP_GRANT_CLUSTER` | Expected `clusterId` in grant |

## Manual checklist (13 tools)

1. `get_grant_capabilities` — `build.revision`, `build.modified`, `toolCount: 13`, no secrets.
2. `list_shared_clusters` — namespaces match grant only.
3. `list_resources` — `coverage` + `collectionComplete`; `truncated` + `collectionComplete: false` when more pages remain.
4. Subject tools — `expectedUid` omitted / empty / match / mismatch / `not_found` on missing object.
5. `explain_resource` — Deployment with `observability.metrics` + pods: Pod metrics **not** `withheld_by_grant` (expect `available`, `metrics_unavailable`, or `partial`).
6. `get_gitops_drift` — populated mirror: `comparisonAvailability`; cache-only miss: `cache_miss`, coverage **not** complete comparison.
7. Denied namespace — identical error for existing vs missing object (`forbidden_scope`).
8. Revoked grant / stale epoch — `grant_not_found` / `stale_epoch`, zero data.
9. Auth — missing / malformed bearer → `401` with `Cache-Control: no-store`.
10. Process list — helper/desktop: **no** bearer in argv (stdio uses grant id only).

## Release-build RC procedure (after operator review)

Prerequisite: **`git status --porcelain` is empty** after approved commits (untracked files make `build.modified=true` in Taskfile).

```bash
cd biebie-kube
git diff --check
COMMIT=$(git rev-parse HEAD)
echo "RC commit: $COMMIT"

go test -count=1 ./internal/mcp/... ./cmd/biebie-kube-mcp/...
(go test -race -count=1 ./internal/mcp/... ./cmd/biebie-kube-mcp/...)

wails3 generate bindings -ts -i
(cd frontend && npm test && npm run build)

wails3 task darwin:package APP_VERSION=0.2.24

DESKTOP=bin/biebie-kube.app/Contents/MacOS/biebie-kube
HELPER=bin/biebie-kube.app/Contents/MacOS/biebie-kube-mcp
shasum -a 256 "$DESKTOP" "$HELPER"
go version -m "$DESKTOP" | rg 'buildRevision|buildModified|appVersion'
```

Launch the **packaged** app (production channel). With a disposable grant, call `get_grant_capabilities` and expect:

- `registeredToolCount: 13`
- `build.revision` = `$COMMIT` (full SHA)
- `build.modified: false`
- `build.revisionSource` set (`build_metadata` or `go_buildinfo`)
- `build.version` matches `APP_VERSION`

Record Desktop SHA-256 and the sanitized capabilities JSON in `docs/mcp-release-readiness.md` §14.

Do not treat `modified=true` dev builds or dirty-tree task stamps as release proof.

### RC record (2026-12-11)

Executed per checklist above on clean tree `6ba8217` (baseline `aa8cca2`). Desktop/helper SHA-256 and dependency provenance are in release-readiness §14. Packaged stdio round-trip and live `get_grant_capabilities` were **not** completed on this host (no local grant token; loopback HTTP disabled).