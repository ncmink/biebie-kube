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
| Missing / invalid / expired / revoked | Missing live request: **401**. Invalid `Bearer not-a-token` on the **currently running** desktop: **500** `invalid bearer` (SDK treated a non-`ErrInvalidToken` as internal). Verifier now returns `auth.ErrInvalidToken` so later builds answer **401** without internal text. Expired and revoked covered by `TestRemoteExpiredAndUnknownRejected` and `TestRemoteMissingInvalidRevoked`. |
| Cluster / namespace / kind | `TestRemoteScopeDenials` rejects another cluster, another namespace, and `secrets` before any Kubernetes call. |
| Grok connector | **Not run in this session.** Earlier initialize **HTTP 200 / protocol 2025-03-26** is recorded from the user; it is not a Grok tools smoke test. Do not claim Grok compatibility. |
| `https://kube-mcp.biebie.net/` | **404** (no MCP mount on `/`). MCP path is `/mcp`. |

Automated: `go test ./internal/mcp/remote ./internal/mcp/httptransport ./internal/mcp` passed after the prefix and 401 mapping changes. |

## P2-0a validation (actually run)

- `go build ./...` (darwin), `GOOS=windows` and `GOOS=linux` builds of `internal/mcp/...` and the helper: pass.
- `go test -race ./internal/mcp/... ./cmd/biebie-kube-mcp/...`: pass, including new discovery and channel-probe tests and a real transitive import guard.
- `go list -deps ./cmd/biebie-kube-mcp`: no `k8s.io`, cluster, resources, incident or dispatcher packages; binary 36 MB → 7.5 MB.
- `wails3 task common:build:mcp-helper`: release build prints `…/biebie-kube/mcp`, `DEV=true` prints `…/biebie-kube-dev/mcp`; Windows amd64 cross-build produces a PE32+ binary.
- Rebuilt dev helper reached the running desktop over the bridge (structured `grant_not_found` for an expired grant).

Not yet run: full `wails3 dev` session with the new copy step, `wails3 task darwin:package` / `package:universal`, NSIS and nfpm packaging, Wails binding regeneration (`McpOverview` gained `helperProblem` and `helperSearched`).
