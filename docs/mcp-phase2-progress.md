# MCP Phase 2 — progress

Baseline: commit `009c33f` (Phase 1 MCP, previously untracked).

## P2-0 audit findings (2026-11-27)

Source code is the reference; findings below were verified in code or by running the helper.

### Release blockers found in Phase 1

| Finding | Status |
|---|---|
| `common:build:mcp-helper` built without `-tags production`, so a packaged helper read `biebie-kube-dev/mcp` while the release desktop writes `biebie-kube/mcp` | Fixed (P2-0a) |
| Helper transitively linked `internal/mcp`, `internal/cluster`, `internal/resources`, `internal/incident` and 422 `k8s.io` packages; the import guard test used `build.FindOnly` and checked nothing | Fixed (P2-0a) |
| `wails3 dev` runs the desktop from `bin/<app>.dev.app/Contents/MacOS`, where the helper was never copied → "Helper: Not found" | Fixed (P2-0a) |
| Windows NSIS and Linux nfpm packages did not ship the helper | Fixed (P2-0a) |
| `explain_resource` reads Events, related Pods and other-namespace pods regardless of grant permissions, and exports raw condition/event messages in `facts` | Open (P2-0c) |
| Raw Kubernetes API errors (may include RBAC usernames) returned to clients via `ErrPartial` | Open (P2-0b) |
| `grant.Store.Authorize` writes `LastAccessAt` under `RLock`; `Service.enabled` unsynchronised; token comparison not constant-time | Open (P2-0b) |
| Expired, revoked and unknown grants all return `grant_not_found`; seven scope failures collapse into `forbidden_scope`; `kind: "Pod"` rejected as "not available through MCP" | Open (P2-0b) |
| `list_shared_clusters` returns `namespaces: []` for all-namespace grants with no flag | Open (P2-0d) |
| `internal/mcp` dispatcher and `internal/mcp/bridge` have no tests | Open (P2-0e) |

### Resource coverage matrix (desktop catalogue: 37 built-in kinds + CRDs)

| MCP status | Kinds |
|---|---|
| Implemented | pods, deployments, statefulsets, daemonsets, replicasets, jobs, cronjobs, services, persistentvolumeclaims, nodes (cluster-scoped opt-in) |
| Partial | `explain_resource` (leaks, see above); namespaces (grant view only) |
| Missing — P2-1 via `resources.Row` + per-kind field allowlist | ingresses, ingressclasses, endpoints, endpointslices, networkpolicies, horizontalpodautoscalers, poddisruptionbudgets, configmaps (metadata only), resourcequotas, limitranges, persistentvolumes, storageclasses, namespaces, replicationcontrollers, priorityclasses, runtimeclasses |
| Missing — P2-2, explicit permission | serviceaccounts (metadata), roles, rolebindings, clusterroles, clusterrolebindings, events (safe projection), pod/node metrics, node capacity, scheduling headroom |
| Existing services, not exposed — P2-3 | Explain Why, related resources, Certificate Health, Argo CD status/ownership, GitOps diff summary, legacy GPU capacity |
| Prohibited | secrets (including names), leases, mutating/validating webhooks, generic CRDs/custom resources, logs, exec, port-forward, raw YAML |
| Not supported by the desktop — no permission | volumeattachments, DRA, Argo Rollouts, Helm (catalog entry `helm.releases` maps to `secrets` and stays disabled) |

Decisions recorded: Secrets prohibited entirely; Kubernetes-style kind aliases normalised to canonical ids before authorization; Explain leak fixed in P2-0.

## Slices

| Slice | Scope | Status |
|---|---|---|
| P2-0a | Helper discovery, channel pairing, packaging, helper dependency isolation | Done |
| P2-0b | Error taxonomy, sanitised errors, kind aliases, race fixes | Next |
| P2-0c | Explain scope enforcement | Planned |
| P2-0d | `get_grant_capabilities`, `list_allowed_namespaces`, `list_available_resources` | Planned |
| P2-0e | Dispatcher and bridge tests | Planned |
| P2-1 … P2-6 | As specified | Planned |
| P2-7 | Optional loopback Streamable HTTP + remote bearer + Agent Access publication (Tobiro hint / manual tunnel) | Design: [`mcp-remote-transport-design.md`](mcp-remote-transport-design.md) |
| P2-7a | `remote` credential store (TTL, rotate, revoke, grant cascade) | Done |
| P2-7b | Desktop Streamable HTTP → shared `dispatch` on `127.0.0.1:17890/mcp` | Done |
| P2-7c | Host/Origin/no-cache + transport binding + tests | Done |
| P2-7d | Agent Access UI (remote MCP + manual Tobiro guide) | Done |
| UX-00…07 | Client-centric Agent Access workspace redesign (`Agents`, `Connections`, `Activity`, 4-step `Connect agent` wizard, `AgentDetailDrawer`, `TunnelSetupDialog`, `AccessPolicyBar`) | Done |
| P2-7e | Tobiro metadata-only hint (optional; protocol/deeplink) | Deferred |

## Agent Access UX redesign (2026-11-27)

Replaced the monolithic implementation-centric `SettingsAgentAccess.vue` with a client-centric workspace (`biebie-kube/frontend/src/components/settings/agent/`):
- **Internal sub-tabs**: `Agents` (default), `Connections` (compact Local + Remote MCP cards with collapsible diagnostics and `TunnelSetupDialog`), and `Activity` (operational audit table with Agent/Transport/Cluster/Namespace/Action/Outcome/Time filters, human-friendly tool names, and grouped repeated failures).
- **4-step `ConnectAgentWizard`**: Presets (`Cursor`, `Claude Code`, `Codex`, `Gemini CLI`, `Grok`, `Custom agent`), searchable namespace selection, category-grouped implemented permissions (`GrantableCatalog()`), human-friendly durations, one-time `rmcp_…` reveal, and safe rollback of only the newly created grant if remote bearer issuance fails.
- **Grant/credential accuracy**: 1:N grant-to-remote-credential mapping without merging same-named grants, orphaned remote credential detection (`Grant unavailable`), distinct `Revoke bearer` vs `Revoke grant & access`, and progressive disclosure for internal IDs/paths.
- **Minimal backend DTO addition**: Exposed `transport` and `publicationId` on `domain.McpActivityEntry` and organized `permissions.Catalog()` categories into the 10 logical groups while keeping `GrantableCatalog()` strictly read-only and implemented-only.
- **Note**: P2-7 Remote MCP release validation remains open until a live Grok connector tools smoke test is executed.

## P2-7 verification (2026-11-27)

P2-7 is **not closed**. Tobiro P3 and `biebie-protocol` were not changed.

| Check | Result |
|---|---|
| `rmcp_` on the bearer | Publication ids were `rmcp_…` but the revealed secret was raw base64url. Fixed: revealed bearer is `rmcp_` + base64url(32 bytes). Hash is still SHA-256(salt \|\| raw bytes). Credentials minted before this change must be rotated. |
| Local grant token on HTTP | `AuthorizeHTTPBearer` rejects std-encoding grant file tokens and `rmcp_`-prefixed grant bytes. `TestRemoteScopeDenials`. |
| Hash at rest | `rmcp_*.meta` stores `salt` and `secretHash` only. `TestRemoteHashAtRestOmitsPlaintext`. |
| `Cache-Control: no-store` | Middleware sets it on the response writer, including SSE `Write`/`Flush`. Live `POST https://kube-mcp.biebie.net/mcp` without a token returned **401** with `cache-control: no-store` (2026-11-27 11:03 UTC). |
| `tools/list` and `tools/call` | Official MCP Go SDK client against the loopback handler: `TestSDKToolsListAndCall` passed (`list_shared_clusters`). Not re-run through the public tunnel with a live grant. |
| Missing / invalid / expired / revoked | **Verified on live rebuilt desktop (`127.0.0.1:17890`, PID `43131`, 2026-11-27):** Missing `Authorization` → `401 Unauthorized` (`Cache-Control: no-store`); invalid `Bearer not-a-token` → `401 Unauthorized` (`Cache-Control: no-store`, confirming `sdkauth.ErrInvalidToken` fix is live); invalid `Host: evil.example:17890` → `400 Bad Request`; invalid `Origin: https://evil.example` → `403 Forbidden`. Expired and revoked covered by `TestRemoteExpiredAndUnknownRejected` and `TestRemoteMissingInvalidRevoked`. |
| Cluster / namespace / kind | `TestRemoteScopeDenials` rejects another cluster, another namespace, and `secrets` before any Kubernetes call. |
| Rotation & revocation cascade | `TestRemoteCreateAuthorizeRotateRevoke` (old `rmcp_` rejected immediately after rotate; new `rmcp_` works; revoke immediately fails), `TestActivityExposesTransportAndPublicationMetadata` (revoking remote publication preserves grant), `TestServiceRemoteCascadeOnGrantRevoke` (revoking grant cascades to remote publications). |
| Desktop restart & orphaned credentials | **Verified (`OI-00`):** `grant.Store` acquires advisory `instance.lock` (`O_NOFOLLOW` / `FILE_FLAG_OPEN_REPARSE_POINT`) and sweeps abandoned `mcp_<uuid>.token` regular files only when exclusive instance ownership is proven; post-restart orphaned `rmcp_*.meta` cannot authenticate or rotate and are auto-cleaned. |
| Remote-only credential isolation audit | **Fixed (`OI-00`):** Remote-only grants (`CredentialMode: "remote"` / `IssueLocalToken: false`) generate zero local secret bytes and write zero `mcp_<id>.token` files, reject local bridge calls and `McpClientConfig`, and display `Remote` in Agent Access unless the user explicitly issues dual access. |
| Local `stdio` & Packaging regression | **Verified (2026-11-27):** `wails3 task darwin:package` succeeded (`bin/biebie-kube.app/Contents/MacOS/{biebie-kube,biebie-kube-mcp}`, ad-hoc codesign verified, release helper `--print-data-dir` → `…/biebie-kube/mcp`; dev `.dev.app` helper → `…/biebie-kube-dev/mcp`). `stdio` JSON-RPC `initialize` & `tools/list` verified on helper binary; bridge round-trip verified via `go test -race ./internal/mcp/...`. |
| Agent Access wizard regression | **Verified:** Wails TS bindings regenerated (`McpOverview`, `McpActivityEntry`), `vue-tsc --noEmit` & `vite build --mode production` passed, live `rmcp_*.meta` creation verified on disk, Dark/Light UI verified. |
| Grok connector live resource calls | **Pending external operator smoke test.** Requires interactive xAI Grok session calling the user-owned public HTTPS tunnel (`https://kube-mcp.biebie.net/mcp`) with a live `rmcp_` bearer (`tools/list` + `tools/call`). Untested external check intentionally kept open. |
| `https://kube-mcp.biebie.net/` | **404** (no MCP mount on `/`). MCP path is `/mcp`. |

Automated: `go test -race ./internal/mcp/... ./cmd/biebie-kube-mcp/...` passed. Next track: [`docs/mcp-operational-intelligence-progress.md`](mcp-operational-intelligence-progress.md).

### OI-01 follow-up (2026-11-28)

- **Second-instance safety**: a desktop instance that cannot acquire `instance.lock` no longer writes `mcp_*.token` files and no longer starts the bridge, so it cannot rewrite `endpoint.txt` (`TestLocklessInstanceCannotWriteCredentialFiles`).
- **Grant clones**: secret-free grant clones deep-copy their authorization maps (`TestSecretFreeCloneCannotMutateStoreAuthorization`).
- **New tool**: `get_grant_capabilities` is registered on stdio and Streamable HTTP from a shared `internal/mcp/tools` registry.
  - `TestSDKToolsListAndCall` now asserts the exact five-tool set over HTTP.
  - `TestRegisterExposesEveryToolAndRoutesByName` covers the shared registry used by the stdio helper.
- **Error sanitization**: raw upstream errors are no longer returned on any tool path (`sanitizeError`).
- The live Grok `tools/call` gate is **still pending**.

### OI-02 follow-up (2026-11-28)

- **19 listable resource kinds (5 tools unchanged)**: Added positive-allowlist projections and `(apiGroup, version, resource, namespaced)` authorization checks for `horizontalpodautoscalers`, `poddisruptionbudgets`, `configmaps` (metadata & key counts projected; full `v1/ConfigMap` read stays inside the desktop process), `ingresses`, `endpointslices`, `networkpolicies`, `persistentvolumes` (`cluster_scoped_inventory`), `storageclasses` (`cluster_scoped_inventory`), and `namespaces` (`cluster.namespaces`), while safely enriching the original 10 kinds without broadening existing grants.
- **Strict namespace isolation & reference filtering**: `cluster_scoped_inventory` never widens namespace access; restricted `Namespace` calls issue individual authorized `GET`s rather than `LIST` + post-filtering; cross-resource references (`controlledBy`, `nodeName`, `serviceName`, `scaleTargetRef`, `backendServices`, `targetRefs`, `claimRef`, `storageClassName`, `volumeName`) are gated on target permissions and recorded in `withheldRefs` when omitted.
- **Lossless 64 KiB pagination & bound cursors**: Default page size `50` (max `100`), HMAC cursors bound to `(grantId, clusterId, sessionEpoch, apiGroup, resource, namespaceScope, queryParams)`, and `CursorState.Overflow` buffering so 64 KiB truncation never skips authorized items.
- **Deterministic macOS parallel test fix**: Replaced the per-test `/bin/sh` script in `internal/mcp/helper_test.go` with `os.Executable()` + `TestMain` env-var probe handling so full parallel `go test -count=1 ./...` passes reliably without touching `internal/mcp/helper.go`.
- The live Grok `tools/call` gate remains **pending** external operator execution.

### OI-RC follow-up (2026-11-28)

- Feature freeze after OI-06; no new tools.
- Full `go test -count=1 ./...` **Verified** on macOS (unrestricted).
- AppImage (`HELPER_BINARY`) and MSIX staging updated to include `biebie-kube-mcp`; native package builds **Not executed**.
- Canonical go/no-go: [`docs/mcp-release-readiness.md`](./mcp-release-readiness.md) — **conditional no-go** until live Grok/HTTPS and native AppImage/MSIX verification.

### OI-RC.1 follow-up (2026-11-28)

- Operator-reported Grok smoke: 11/13 tools successfully called; `get_gitops_status` and `get_gitops_drift` returned “tool not found.”
- No leakage, rate limiting, or timeout was observed, but this does not replace the exhaustive security matrix.
- D1–D10 corrective status and retest evidence are recorded in [`mcp-live-integration-defects.md`](./mcp-live-integration-defects.md).
- Development / observe-only pilot: **GO WITH CONDITIONS**. Production: **NO-GO**.
- Native AppImage/MSIX verification and fresh packaged stdio/loopback/public HTTPS/Grok retests remain outstanding.

### OI-RC.3 follow-up (2026-11-28)

- Live test 3 over direct HTTPS: 13 tools discovered, 12 successful; drift `cache_miss` (not drift validation); build revision/modified `unknown`.
- Fixed:
  - N3: Desktop builds lost VCS data to `-buildvcs=false`; Taskfiles now stamp revision and modified state, and `revisionSource` is reported.
  - N5: authorized Pending Pod capacity is no longer `withheld_by_grant`.
  - N6: an authorized missing subject returns `not_found` before any ownership or compare work.
  - Subject UID exported on drift `cache_miss`.
  - Structured summary `budget`.
- Expected behavior: N7 (`mode` never supported, now documented) and D8 (Normal BackOff matches its source).
- Validation: full `go test ./...`, race suites, frontend test/build, bindings, helper isolation and cross-builds, `git diff --check` — all **Verified**. The running Desktop process was inspected; a live `get_grant_capabilities` read was not.
- Release-freeze audit (bounded): N8 (Explain Pod metrics authorization label), N9 (`list_resources` `collectionComplete`), smoke doc [`mcp-smoke-validation.md`](./mcp-smoke-validation.md). No new tools/kinds; no commit in audit pass.
- **Final live HTTPS acceptance (test 4):** all 13 tools callable; N8/N9 live-verified; N1/N5/N6 no regression; 401/no-store; GitOps `cache_miss` not treated as drift success; no bearer in argv. Feature frozen — no OI-RC.4 without new release blocker.
- Development pilot: **GO WITH CONDITIONS**. Production: **NO-GO**. Details: [`mcp-live-integration-defects.md`](./mcp-live-integration-defects.md).

### OI-RC.2 follow-up (2026-11-28)

- Live test 2 over direct HTTPS: 13 tools discovered, 12 called, `get_gitops_drift` correctly `cache_miss`. D2/D3/D4/D10 verified live. The Grok connector is still blocked (connector configuration and discovery).
- Fixed: N1 (`expectedUid` honored by drift/explain/GitOps ownership), N3 (sanitized build provenance), N4 (drift coverage no longer claims completion on `cache_miss`; cache-only Git cannot lazy-fetch partial-clone blobs), D5–D9 refinements.
- N2: server returns 401 with `no-store` for missing/malformed/unknown/expired/revoked bearers and 200 for a valid one. `mcp-remote` OAuth/DCR errors are client fallback behavior. Static-header guidance is in [`mcp-setup.md`](./mcp-setup.md).
- Validation: full `go test ./...`, race suites, frontend test/build, bindings, helper isolation and cross-builds, `git diff --check` — all **Verified**.
- Remaining, separate gates: Grok connector retest, packaged stdio, loopback HTTP, AppImage, MSIX, real cached Git comparison, and operator revocation of bearers ever passed in process arguments.
- Development pilot: **GO WITH CONDITIONS**. Production: **NO-GO**. Details: [`mcp-live-integration-defects.md`](./mcp-live-integration-defects.md).

### OI-06 follow-up (2026-11-28)

- **13 MCP tools**: `get_gitops_status`, `get_gitops_drift`.
- **Permissions**: `gitops.argocd`, `gitops.drift` (split; drift requires explicit consent).
- **Cache-only drift**: `git.Cache.OpenCached` — no network on MCP compare path.
- **Validation**: race suite pass on listed packages; `npm test` + `npm run build`; bindings regenerated.
- **Release**: implementation track complete; live Grok / full `./...` on clean host remain gated (see `mcp-operational-intelligence-progress.md` §4).

### OI-05 follow-up (2026-11-28)

- **11 MCP tools**: `get_certificate_health` reuses `certhealth.Service.Report` → `export.CertHealthFromReport` (allowlisted; no PEM/CSR bodies/commands).
- **New permission**: `cert.health.read` (distinct from evidence-only `cert.health`; requires `cluster_scoped_inventory`; not a 21st listable kind).
- **Security**: `nodes.nodes` gates node filter and node identity; denied calls issue no certificate collection (`oi05_test.go`).
- **Validation**: `go test -count=1` (MCP packages green; unrelated unix-socket tests fail in sandbox), race on mcp/certhealth/incident/resources/cmd, `npm test` + `npm run build`, bindings regenerated.

### OI-04 follow-up (2026-11-28)

- **10 MCP tools**: `get_cluster_summary`, `get_node_capacity` on grant-scoped builder + shared `BuildNodeCapacitySnapshot` / `nodeCapacity()` math.
- **New permission**: `nodes.capacity` (cluster-scoped, explicit cross-namespace aggregate consent).
- **Security**: cluster summary never calls `Overview()`; warning aggregates require `events.read` (not evidence-only); node capacity leaks zero workload identities; node live usage withheld (`withheld_by_grant`).
- **Validation**: `go test -count=1 ./...`, race on mcp/incident/resources/cmd, `npm test` + `npm run build`, bindings regenerated.

### OI-03 follow-up (2026-11-28)

- **8 MCP tools / 20 listable kinds**: Added `get_related_resources`, `get_resource_events`, `get_resource_metrics`; direct listable `events` via `events.read` while `observability.events` stays evidence-only for `explain_resource`.
- **New permissions**: `events.read`, `observability.metrics` (grantable only; existing grants do not auto-gain tools or direct-read).
- **Validation**: `go test -count=1 ./...`, `go test -race` on `mcp`/`incident`/`resources`/`cmd/biebie-kube-mcp`, `npm test`, `npm run build`, bindings regenerated.
- Live Grok `tools/call` for new tools: **pending** (same external gate).

## P2-0a validation (actually run)

- `go build ./...` (darwin), `GOOS=windows` and `GOOS=linux` builds of `internal/mcp/...` and the helper: pass.
- `go test -race ./internal/mcp/... ./cmd/biebie-kube-mcp/...`: pass, including new discovery and channel-probe tests and a real transitive import guard.
- `go list -deps ./cmd/biebie-kube-mcp`: no `k8s.io`, cluster, resources, incident or dispatcher packages; binary 36 MB → 7.2 MB.
- `wails3 task common:build:mcp-helper`: release build prints `…/biebie-kube/mcp`, `DEV=true` prints `…/biebie-kube-dev/mcp`; Windows amd64 cross-build produces a PE32+ binary.
- `wails3 task darwin:package` & Wails binding regeneration (`wails3 generate bindings -ts`): **verified pass (2026-11-27)** — `bin/biebie-kube.app/Contents/MacOS/biebie-kube` (53 MB) + `biebie-kube-mcp` (7.2 MB), `codesign --verify --deep --strict` OK.

Not yet run on native target OS: Windows NSIS installer execution, Linux nfpm `.deb`/`.rpm` installation (Linux AppImage and Windows MSIX do not yet bundle `biebie-kube-mcp`), and external live Grok SaaS `tools/call` smoke test.
