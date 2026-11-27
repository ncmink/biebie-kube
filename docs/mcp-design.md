# Biebie Kube MCP (Phase 1)

Read-only Semantic MCP for local AI clients (Cursor, Claude Code). The desktop owns grants, cluster sessions, and safe projections. A separate `biebie-kube-mcp` helper speaks MCP over stdio and forwards tool calls to the desktop over authenticated local IPC.

## Architecture

```mermaid
flowchart LR
  Client[CursorOrClaudeCode] -->|"stdio MCP"| Helper[biebie_kube_mcp]
  Helper -->|"unix socket or named pipe, token per request"| Bridge[McpBridge]
  subgraph desktop [BiebieKube desktop process]
    Bridge --> Authz[GrantAuthorizer]
    Authz --> Export[SafeProjection]
    Export --> Domain[ResourcesAndIncident]
    Domain --> Session[ClusterManagerSession]
  end
  Session -->|"existing RBAC identity"| K8s[KubernetesAPI]
```

- **Helper** (`cmd/biebie-kube-mcp`): MCP Go SDK v1.8, stdio only, no `client-go`.
- **Bridge** (`internal/mcp/bridge`): 0700 data dir, socket 0600 (macOS) or owner-only named pipe (Windows). One JSON request per connection; bearer token on every call.
- **Grants** (`internal/mcp/grant`): in-memory, 30-minute default lifetime, 256-bit token + 0600 token file per grant; revoked on user action, expiry, desktop exit, cluster auth failure, or session epoch mismatch.
- **Export** (`internal/mcp/export`): positive kind allowlist, typed DTOs, enumerated reasons; no manifests, logs, secrets, or free-form API errors.

## Threat model (summary)

| Risk | Mitigation |
|------|------------|
| Other OS users | Directory, socket, and pipe permissions |
| Same-user processes | Not isolated from token files; documented limitation |
| MCP client / provider | Receives all granted exports; user must trust client |
| Stale objects | Optional `expectedUid`; session epoch checked before and after read |
| Exhaustion | 5s deadline, 4 concurrent per grant, 8 global, 100 rows/page, 64 KiB response, 60 calls/min (grant rate limit planned) |

## Grants and scopes (contract v2)

- **Grant contract version `2`** with explicit **resource permission IDs** (default deny).
- Namespace allowlist or explicit **all_namespaces** opt-in; cluster-scoped reads require separate **cluster_scoped_inventory** capability.
- Implemented permissions: workloads (pods–cronjobs), services, PVCs, nodes (with both permission + cluster opt-in).
- Planned permission rows appear in UI but cannot be granted until export exists.
- Tools (unchanged): `list_shared_clusters`, `list_resources`, `get_resource_summary`, `explain_resource`.
- Legacy v1 grants (no permissions) are rejected at authorization.
- Scoped Explain withholds cluster-wide pod/node overview on namespace-only grants (`withheld_by_grant` / missing coverage).
- Policy: separate from `internal/policy` (write gate); export uses allowlist only.

## Phase 1 non-goals

Remote MCP, mutations, generic Kubernetes proxy, raw logs/manifests, `biebie-protocol` IPC changes, Linux helper support in release packaging.

**Phase 2 remote transport** (optional loopback Streamable HTTP, user-owned tunnel, separate remote bearer credentials) is specified in [`mcp-remote-transport-design.md`](mcp-remote-transport-design.md); stdio helper remains the default.