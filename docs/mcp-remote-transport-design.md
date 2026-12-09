# MCP remote transport (Streamable HTTP) — design

Status: **approved — P2-7a–7d implemented in Biebie Kube** (Tobiro / `biebie-protocol` unchanged). Builds on Phase 1 stdio + local bridge (`docs/mcp-design.md`).

## Approved decisions (2026-11-27)

| Topic | Decision |
| --- | --- |
| Stdio helper + bridge | Preserved |
| Remote transport | Optional embedded Streamable HTTP MCP |
| Default listener | `127.0.0.1:17890`, path `/mcp` |
| Remote HTTP | **Disabled by default** |
| Remote bearer TTL | Default **4h**, max **24h**, never beyond grant expiry |
| Credential storage | SHA-256 digest at rest; `crypto/rand` ≥256 bits; `rmcp_` prefix |
| Tobiro | **Manual setup guide only** — no deeplink/IPC in this slice |
| Forbidden | Embedded cloudflared, Biebie relay, `biebie-protocol` v3, K8s mutations |
| Transport binding | Grant token → bridge/stdio only; remote bearer → HTTP only; **Remote-only grants mint no local `.token` file (`OI-00`)** |

## Goals

| Goal | Detail |
|------|--------|
| Optional embedded transport | Streamable HTTP MCP on **loopback only**, alongside unchanged stdio helper |
| Reuse enforcement | Same `internal/mcp.Service` dispatch, `grant` scopes, `authz`, `export`, and `grant.Limits` |
| Transport-bound credentials | **Remote bearer** credentials separate from grant token files; finite TTL, rotate, revoke |
| Publication UX | Agent Access: **(1) Publish with Tobiro**, **(2) Manual external tunnel** |
| User-owned public URL | Every user brings their own HTTPS hostname; tunnel runs **outside** Biebie Kube |
| Documentation URL | `https://kube.biebie.net/mcp` documents setup only — **not** a shared MCP endpoint |

## Non-goals

- Replace or weaken stdio + `biebie-kube-mcp` helper (default path stays Command/stdio).
- Embed **cloudflared** (or any tunnel daemon) process management in Biebie Kube.
- Operate a **central Biebie-hosted MCP relay** or shared `mcp.biebie.net` backend.
- Send **MCP grant tokens**, kubeconfig, Kubernetes credentials, or tunnel secrets over `biebie-protocol` or to Tobiro.
- Require Tobiro (manual tunnel must work with Tobiro absent).

## Current baseline (Phase 1)

```mermaid
flowchart LR
  subgraph client [Local MCP client]
    Cursor[Cursor / Claude Code]
  end
  Helper[biebie_kube_mcp stdio]
  Bridge[unix socket / named pipe]
  subgraph desktop [Biebie Kube desktop]
    Svc[mcp.Service.Serve]
    Grants[grant.Store grant token]
    Export[export + authz]
  end
  Cursor --> Helper
  Helper -->|"grant token file"| Bridge
  Bridge --> Svc
  Svc --> Grants
  Svc --> Export
```

- **Grant token**: 256-bit secret, `mcp_<uuid>.token` under app MCP data dir, used only on the **bridge** transport.
- **Tobiro today** (`internal/access`): profile status, handoff consume, session-changed callback — **references only** per `biebie-protocol` (“Never carries secrets”).

## Target architecture

```mermaid
flowchart TB
  subgraph remote [User public HTTPS hostname]
    RemoteClient[Remote MCP client e.g. Grok]
  end
  Tunnel[User tunnel cloudflared ngrok SSH etc]
  Loopback["127.0.0.1:MCP_HTTP"]
  subgraph desktop [Biebie Kube desktop]
    HTTP[Streamable HTTP handler]
    Remote[remote.Store bearer cred]
    Svc[mcp.Service same Serve path]
    Bridge[bridge unchanged]
    Grants[grant.Store]
  end
  Helper[biebie_kube_mcp stdio]
  LocalClient[Cursor stdio]

  RemoteClient --> Tunnel --> Loopback
  Loopback --> HTTP
  HTTP -->|"remote bearer only"| Remote
  Remote -->|"maps to grant ID"| Grants
  HTTP --> Svc
  LocalClient --> Helper --> Bridge --> Svc
```

Principles:

1. **One dispatch path**: tool execution remains `Service.Serve(ctx, credential, tool, params)` after authorization resolves to a `grant.Record`.
2. **Credential separation**: bridge accepts **grant token** bytes only; HTTP accepts **remote bearer** only (reject grant token on HTTP to prevent file-token reuse over the network path).
3. **Loopback bind**: TCP listener on `127.0.0.1` (IPv4) and optionally `::1` disabled by default if dual-stack complicates Host checks; document chosen behaviour per platform.
4. **No secrets in Tobiro IPC**: only **publication metadata** (see below).

## Remote bearer credential model

New package: `internal/mcp/remote` (name tentative).

| Field | Purpose |
|-------|---------|
| `ID` | `rmcp_<uuid>` publication id (safe to show in UI and pass to Tobiro) |
| `GrantID` | Bound grant `mcp_…` |
| `Secret` | 256-bit bearer, shown once on create/rotate; stored hashed at rest (see below) |
| `ExpiresAt` | **≤ grant `ExpiresAt`**; default cap e.g. 4h or match grant lifetime UI choice |
| `RotatedFrom` | Optional lineage for audit |
| `RevokedAt` | Explicit revoke |

Operations (desktop API + UI):

- **Enable remote access** per active grant → creates publication + bearer (one-time reveal).
- **Rotate** → new secret, previous secret invalid immediately.
- **Revoke publication** → invalidates bearer; grant may remain active for stdio.
- **Grant revoke / desktop exit / grant expiry** → cascade revoke all publications for that grant.

Storage:

- In-memory map + optional `rmcp_<id>.meta` (JSON without secret) under MCP data dir `0700`.
- Secret: prefer **hashed** storage (e.g. `SHA-256` of secret with random salt) for comparisons; show plaintext only at create/rotate. Alternative acceptable for v1: re-derive from encrypted blob in desktop keychain later — document trade-off in implementation slice.

Authorization flow (HTTP):

```text
Authorization: Bearer <remote-secret>
  → remote.Store.Authorize(secret)
  → grant.Store.Authorize(grantToken)  // internal, no network
  → existing session epoch + limits + tools
```

Audit: extend `grant.Audit` with transport=`http`, `publication_id`, without logging bearer material.

## Streamable HTTP server (desktop)

Implementation sketch in `internal/mcp/httptransport` (name tentative).

- **SDK**: `github.com/modelcontextprotocol/go-sdk/mcp` `NewStreamableHTTPHandler` + `auth.RequireBearerToken` (v1.8+).
- **Lifecycle**: started when user enables “Remote access” for at least one grant or global toggle “Allow loopback HTTP MCP”; stopped when disabled, last publication revoked, or desktop shutdown.
- **Endpoint record**: write `mcp-http.address` beside existing bridge `mcp-bridge.address` (pattern match `internal/mcp/bridge`).
- **Path**: single mount e.g. `/mcp` (configurable constant; document for tunnel `ingress` rules).

Security middleware (outermost → handler):

| Control | Behaviour |
|---------|-----------|
| Bind address | `127.0.0.1` only; reject `0.0.0.0` / LAN |
| `Host` | Allow `127.0.0.1`, `localhost`, `[::1]` with port matching listener |
| `Origin` | If present, must be empty or match loopback; else `403` (blocks casual browser CSRF) |
| Authentication | Bearer required on every request; constant-time compare |
| Scope isolation | Each MCP session tied to one publication → one grant; no cross-grant session reuse |
| Resource limits | Reuse `grant.Limits` (concurrency, rate, response size, deadlines) |
| Caching | `Cache-Control: no-store`, `Pragma: no-cache` on all responses |
| Body size | Align with bridge `maxMessageBytes` (1 MiB) |
| TLS | None on loopback (tunnel terminates TLS on user hostname) |

Tool registration: register the same four tools as `cmd/biebie-kube-mcp/main.go`, each calling `Service.Serve` with the grant token resolved from the publication (in-process, not bridge).

**stdio helper unchanged**: still reads grant token file; does not open HTTP.

## Agent Access — publication options

### Common UI state (per grant)

When remote access is enabled:

- Loopback URL: `http://127.0.0.1:<port>/mcp`
- Publication id: `rmcp_…`
- Remote bearer: copy once after create/rotate (Wails clipboard API, not `navigator.clipboard`)
- **Docs link**: `https://kube.biebie.net/mcp` (setup guide, Grok/Cursor remote examples, threat notes)
- **Client config snippet**: user’s `https://<their-host>/mcp` + bearer placeholder (never Biebie-hosted URL)

### Option 1 — Publish with Tobiro (optional)

**Precondition**: Tobiro installed (`access.Client.Installed`).

User flow:

1. User clicks **Publish with Tobiro** on a grant with active remote publication.
2. Biebie Kube sends **metadata only** to Tobiro via an integration surface (see protocol plan).
3. Tobiro presents its own UI to attach the user’s tunnel (SSH local forward, vendor VPN port exposure, or user-driven external tunnel) — **Tobiro owns tunnel UX**, not Biebie Kube.
4. User completes tunnel; remote client uses **user’s HTTPS URL** + bearer from Biebie Kube UI.

**Metadata payload** (maximal allowed):

```json
{
  "protocol": "biebie-mcp-publication-hint",
  "version": 1,
  "publicationId": "rmcp_…",
  "grantId": "mcp_…",
  "loopbackUrl": "http://127.0.0.1:18432/mcp",
  "path": "/mcp",
  "clientLabel": "Grok Build",
  "expiresAt": "RFC3339"
}
```

Forbidden in payload: `bearer`, grant token, kubeconfig, cluster credentials, tunnel auth.

**Integration mechanism (phased)**:

| Phase | Mechanism | Rationale |
|-------|-----------|-----------|
| **2b-1** | `tobiro://…` deeplink with query params **or** short-lived file handoff under `~/Library/Application Support/Biebie/` | Ships without blocking on `biebie-protocol` version bump |
| **2b-2** | Optional `biebie-protocol` `ipc` method e.g. `mcp.publication.hint` (version 3) | Formal contract once Tobiro implements handler |

Before changing `biebie-protocol`, Tobiro maintainers confirm:

- No secret fields in schema; validate like `context.Validate`.
- Hint is idempotent / dismissible; no automatic tunnel start from Kube.

**Kube → Tobiro call path**: reuse `internal/access.Client` pattern (new method wrapper, not VPN logic). If Tobiro absent, button explains manual path.

### Option 2 — Manual external tunnel

Ship instructions in UI + `kube.biebie.net/mcp`:

- Point tunnel at `http://127.0.0.1:<port>/mcp`
- Examples: Cloudflare Tunnel, ngrok, SSH `-R` — **user runs binaries**
- Emphasize: tunnel must not expose other local services; bearer is a password; rotate on leak
- Grok / remote MCP: HTTPS URL on user domain + bearer header

No Biebie Kube code invokes `cloudflared`.

## Threat model additions

| Risk | Mitigation |
|------|------------|
| LAN exposure | Loopback bind; Host check |
| Stolen bearer via tunnel | Short TTL, rotate, revoke; user-controlled TLS at tunnel |
| Grant token exfiltration over HTTP | HTTP rejects grant tokens |
| Tobiro hint interception | Local IPC / deeplink only; no bearer in hint |
| Cross-grant session hijacking | SDK session `userID` = publication id; bearer maps 1:1 |
| Same-user local attacker | Bearer in clipboard/history; document revoke; unchanged from token-file threat |

## Dependencies and ordering

Recommended implementation order (after design approval):

| Slice | Deliverable | Depends on |
|-------|-------------|------------|
| **P2-7a** | `remote.Store`, domain types, Wails CRUD, cascade on grant revoke | — |
| **P2-7b** | Loopback HTTP server + SDK tools → `Service.Serve` | P2-7a |
| **P2-7c** | Host/Origin/cache middleware, audit fields, tests | P2-7b |
| **P2-7d** | Agent Access UI: enable remote, rotate, manual tunnel panel, docs link | P2-7a |
| **P2-7e** | Tobiro hint (deeplink or IPC) — Tobiro-side handler separate repo | P2-7d + Tobiro design sign-off |
| **P2-7f** | Public doc page at `kube.biebie.net/mcp` (biebie-web or static site) | P2-7d |

**Parallel hygiene** (not blocking 7a, but before wide release): P2-0b error taxonomy, clipboard fix in Agent Access, `formatLifetime` bug.

Open Phase 1 gaps (`docs/mcp-phase2-progress.md`) still apply to all transports (`explain_resource` leaks, etc.).

## Testing strategy

- Unit: `remote.Store` authorize, expiry, rotate, revoke, grant cascade.
- Unit: Host/Origin middleware table tests.
- Integration: `httptest` + SDK client against loopback handler with fake `Service`.
- Manual: cloudflared **user-run** → Grok remote URL; stdio regression with Cursor.
- Negative: grant token on HTTP → `401`; bind address not loopback → fail at start.

## API surface (Wails) — draft

```text
McpEnableRemotePublication(grantID) → { publicationId, bearerOnce, loopbackUrl, expiresAt }
McpRotateRemotePublication(publicationId) → { bearerOnce, expiresAt }
McpRevokeRemotePublication(publicationId)
McpListRemotePublications() → []McpRemotePublicationView // no secrets
McpPublishHintWithTobiro(publicationId) → { accepted, deeplink? }
McpRemoteTransportOverview() → { enabled, loopbackUrl, port, tobiroAvailable }
```

Exact names follow existing `McpService` naming in `service_mcp.go`.

## Documentation updates (post-implementation)

- `docs/mcp-setup.md`: stdio primary; link remote section.
- `docs/mcp-design.md`: note dual transport; Phase 2 remote no longer a non-goal.
- `README.md`: Tobiro optional publication; no cloudflared in app.

## Decision log

| Decision | Choice |
|----------|--------|
| Where HTTP lives | Desktop process, not helper |
| Credential types | Grant token (bridge/stdio) vs remote bearer (HTTP) |
| Tobiro secrets | Never |
| Public endpoint | User hostname only |
| Biebie relay | None |
| SDK transport | Streamable HTTP (go-sdk 1.8) |

## Approval checklist

- [ ] Product: Tobiro hint fields and deeplink vs IPC phasing
- [ ] Security: default remote TTL caps and hash-at-rest for bearer
- [ ] Tobiro: handler for hint + tunnel UX ownership
- [ ] Implement P2-7a after checklist