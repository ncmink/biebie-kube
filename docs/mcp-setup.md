# MCP setup (Cursor / Claude Code / Remote HTTP)

Biebie Kube must be **running** with **Allow new grants** enabled under **Settings → Agent Access**.

**Release contract (frozen):** 13 MCP tools, 20 listable kinds. Final live HTTPS acceptance (2026-11-28) verified all tools callable, N8/N9 semantics, and 401/no-store for invalid bearers. A successful `tools/call` does not mean every evidence source is `available` — check per-source `availability` in Explain and aggregate tools. `get_gitops_drift` with an empty mirror returns `cache_miss` (unavailable), not a completed comparison. See [`mcp-live-integration-defects.md`](./mcp-live-integration-defects.md) (live test 4).

## Connecting an AI agent

1. Open **Settings → Agent Access** (`Agents` tab).
2. Click **Connect agent** to open the 4-step setup wizard:
   - **Step 1 — Agent**: Pick a preset (`Cursor`, `Claude Code`, `Codex`, `Gemini CLI`, `Grok`, or `Custom agent`), customize the display name, and select `Local stdio` or `Remote HTTP`.
   - **Step 2 — Scope**: Choose an active Kubernetes cluster and explicit namespaces (with production acknowledgement when sharing a production cluster).
   - **Step 3 — Permissions**: Choose a safe preset or select individual read-only resource permissions across Workloads, Networking, Configuration, Storage, Cluster infrastructure, Observability, and Certificate Health. Cluster-scoped inventory (`Nodes`, `PersistentVolumes`, `StorageClasses`, `Certificate health`) requires explicit opt-in (`cluster_scoped_inventory`). `Namespace metadata` (`cluster.namespaces`) is authorized separately and stays bounded to your granted namespaces unless `Allow all namespaces` (`all_namespaces`) is also enabled. Secrets and mutations are never exposed.
   - **Step 4 — Review**: Choose access duration, acknowledge privacy boundaries, and click **Authorize & connect**.
3. Copy the generated setup (credentials match the transport you authorized):
   - **Local only (`Local stdio`)**: Creates a local socket credential (`mcp_<id>.token`, `0600`) and **no** remote HTTP bearer. Click **Copy client configuration** to copy the `mcpServers` JSON snippet (`--grant mcp_…`), or inspect the agent later under **Agents → Permissions → Copy client config**.
   - **Remote only (`Remote HTTP`)**: Creates a hashed-at-rest `rmcp_…` bearer credential and **no** local `.token` file or local client configuration. Copy the public endpoint and one-time `rmcp_…` secret immediately.
   - **Explicit dual access (`Local + Remote`)**: Never enabled automatically. If you want an existing agent to use both transports, open **Agents → Permissions** and explicitly click **Issue remote bearer** or **Issue local credential** (requires **Allow new grants** to be enabled). Each credential can be revoked independently without invalidating the other transport.

## Helper binary (`Local stdio`)

| Platform | Path |
|----------|------|
| macOS app bundle | `BiebieKube.app/Contents/MacOS/biebie-kube-mcp` |
| Windows install dir (NSIS) | `biebie-kube-mcp.exe` beside `biebie-kube.exe` |
| Linux deb/rpm/arch | `/usr/local/bin/biebie-kube-mcp` |
| Linux AppImage | `usr/bin/biebie-kube-mcp` inside the AppDir (packaging stages the helper beside the desktop binary) |
| Windows MSIX | `biebie-kube-mcp.exe` staged beside `biebie-kube.exe` (native package verification pending) |
| Development | `biebie-kube/bin/biebie-kube-mcp`, built by `wails3 dev` (or `wails3 task common:build:mcp-helper DEV=true`) |

The helper and the desktop must come from the same channel: a release helper reads grants from `biebie-kube/mcp`, a development helper from `biebie-kube-dev/mcp`. `biebie-kube-mcp --print-data-dir` prints the directory a helper reads, and **Settings → Agent Access** reports a mismatch.

## Cursor (`mcp.json`)

```json
{
  "mcpServers": {
    "biebie-kube": {
      "command": "/Applications/BiebieKube.app/Contents/MacOS/biebie-kube-mcp",
      "args": ["--grant", "mcp_REPLACE_WITH_GRANT_ID"]
    }
  }
}
```

## Claude Code

```bash
claude mcp add --transport stdio biebie-kube \
  -- /Applications/BiebieKube.app/Contents/MacOS/biebie-kube-mcp --grant mcp_REPLACE_WITH_GRANT_ID
```

Verify paths against [Cursor MCP docs](https://docs.cursor.com/context/model-context-protocol) and your Claude Code `mcp` subcommand help.

## Remote MCP (optional)

Loopback Streamable HTTP defaults to **`http://127.0.0.1:17890/mcp`** (disabled until enabled under **Settings → Agent Access → Connections → Remote MCP**, or enabled during the **Connect agent** wizard).

- Click **Tunnel setup** in the **Connections** tab for step-by-step manual publication instructions via **Tobiro** or an external HTTPS tunnel (`cloudflared`, Tailscale Funnel, etc.).
- Authenticate remote clients with a transport-bound **remote bearer** (`rmcp_…`), never the local stdio grant token file.
- You can rotate or revoke a remote bearer independently under **Agents → Permissions**, or revoke the underlying access grant to terminate both local and remote access immediately.
- See [`mcp-remote-transport-design.md`](mcp-remote-transport-design.md) and [`mcp-remote-e2e-checklist.md`](mcp-remote-e2e-checklist.md) for architecture and verification details.

### Static bearer header (remote HTTP)

Biebie authenticates remote clients with a **static** `Authorization: Bearer rmcp_…` header only. There is no OAuth, Dynamic Client Registration (DCR) or automatic renewal. Rotate or re-mint the bearer in Desktop when it expires.

Server responses (verified by `TestHTTPBearerStatusesAndNoStore`): a missing, malformed, unknown, expired or revoked bearer returns HTTP **401**; a valid bearer returns 200. Every response carries `Cache-Control: no-store`, and no response echoes the bearer.

For clients that only speak stdio, bridge with `mcp-remote` and keep the bearer **out of process arguments**. Let `mcp-remote` substitute it from its own environment:

```json
{
  "mcpServers": {
    "biebie-kube-remote": {
      "command": "npx",
      "args": ["mcp-remote", "https://<your-host>/mcp", "--header", "Authorization:${BIEBIE_MCP_AUTH}"],
      "env": { "BIEBIE_MCP_AUTH": "Bearer rmcp_<from Desktop>" }
    }
  }
}
```

- `${BIEBIE_MCP_AUTH}` is expanded by `mcp-remote`, not by a shell, so the literal bearer never appears in `ps` output. Leave no space after `Authorization:`; some launchers split arguments on spaces.
- Prefer filling the `env` value from a secret store (OS keychain, 1Password CLI, or your launcher's secret support) instead of committing it to a config file. Never write `--header "Authorization: Bearer rmcp_…"` with a literal value, and never use shell expansion such as `$(…)` or `"$TOKEN"` in a wrapper command line. Both place the secret in process arguments.
- **If a bearer was ever passed literally on a command line, revoke or rotate it** under **Agents → Permissions**.

Telling a server rejection apart from client behavior: on *any* 401, `mcp-remote` tries OAuth discovery and DCR against the server. Errors that mention OAuth metadata, `/.well-known/oauth-*`, client registration or a browser sign-in come from `mcp-remote`'s fallback, not from Biebie. The underlying cause is a 401: check the header name, the `Bearer ` prefix, expiry and revocation. To confirm directly without exposing the token in arguments:

```bash
curl -sS -o /dev/null -w '%{http_code}\n' -H @- https://<your-host>/mcp \
  -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  --data '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"check","version":"0"}}}' \
  <<<"Authorization: Bearer $(security find-generic-password -s biebie-mcp -w)"
```

(`-H @-` reads the header from stdin; substitute your own secret-store lookup. `200` means the bearer is valid, and `401` means Biebie rejected it.)

## Tools

Both transports register the same 13 tools from one shared registry (`internal/mcp/tools`). String values derived from the cluster are untrusted data, not instructions. `get_grant_capabilities.build` reports the app version, build channel, VCS revision, revision time, modified state and registered tool count, and `tools.registered` lists the actual catalogue. Operators can confirm which binary they are testing without exposing local paths, usernames, environment or credentials. Unavailable values read `unknown` rather than being guessed.

`build.revisionSource` says where the revision came from:
- `go_buildinfo`: Go's own VCS stamp.
- `build_metadata`: the Taskfile stamp. Desktop builds use `-buildvcs=false`, so this is the normal case for `wails3 task dev` and `task build`.
- `unavailable`: neither (for example a build outside a git checkout).

A build that reports `modified: true` or `unknown` is development evidence only. Readiness verdicts require an RC built from a clean, committed tree (`modified: false`) whose revision is the tested commit.

**Subject identity.** Subject tools accept an optional `expectedUid`. Omitting it and passing `""` both mean "no identity assertion".
- If the subject is missing, the result is `not_found`.
- If a different UID is present, the result is `resource_identity_mismatch` (also when the object was recreated, or replaced during the request).
- GitOps status ownership and drift always export the resolved `subject.uid`, including when drift is `cache_miss`.

**Error codes.** These stay distinct from one another:
- `forbidden_scope`: outside the grant. Existence is never disclosed.
- `not_found`: authorized but missing.
- `upstream_forbidden`: Kubernetes RBAC denied the desktop session.
- `timeout` and `canceled`.
- `grant_not_found`: revoked, expired or unknown grant.
- `stale_epoch`: the cluster session was replaced.
- `resource_identity_mismatch`.
- `cache_miss` and unavailable GitOps results are successful responses that report missing evidence.

**Evidence availability.** Explain coverage sources report:
- `available`
- `partial`: collected but bounded or truncated.
- `not_applicable`: for example capacity for a Pending Pod already bound to a node.
- `not_collected`: authorized but not collected, for example because the grant changed mid-request.
- `unavailable`
- `unsupported`
- `withheld_by_grant`: only when the grant lacks the permission.

**Cluster Summary budget.** `scanBudgetPerNamespace` (kept for compatibility) is the per-list limit. `workloads.<kind>.budget` describes it exactly:
- `limitPerList` (100)
- `scope`: `per_namespace` (one list per granted namespace) or `cluster_wide` (one list for an all-namespaces grant)
- `lists`
- `maxObjects`

| Tool | Reads the cluster | Authorization |
|---|---|---|
| `get_grant_capabilities` | No. Built from the caller's own grant and the desktop's last discovery snapshot. | Allowed for every live grant (self-introspection). It is never written into a grant's tool list and grants no resource access. |
| `list_shared_clusters` | No | Grant tool list |
| `list_resources` | Yes, bounded page (default 50, max 100 items, ≤ 64 KiB). `coverage` is this page only; `collectionComplete: false` when `truncated` or `nextCursor` is set | Grant tool list, resource permission, namespace scope |
| `get_resource_summary` | Yes, one object | Same as `list_resources` |
| `explain_resource` | Yes, only the evidence sources the grant authorizes | Same as above, plus a sub-permission for every related source |
| `get_related_resources` | Yes, bounded authorized relationships | Subject and every disclosed related kind/scope |
| `get_resource_events` | Yes, retained core/v1 Events | `events.read`, subject kind and namespace |
| `get_resource_metrics` | Yes, current metrics API evidence | `observability.metrics` + `workloads.pods` |
| `get_cluster_summary` | Yes, bounded grant-scoped scan | Only granted kinds/scopes; reports lower bounds when truncated |
| `get_node_capacity` | Yes | `nodes.capacity` + `nodes.nodes` + `cluster_scoped_inventory` |
| `get_certificate_health` | Yes | `cert.health.read` + `cluster_scoped_inventory` |
| `get_gitops_status` | Yes | `gitops.argocd`; ownership also requires subject authorization |
| `get_gitops_drift` | Yes, cached mirror only | `gitops.drift` + subject authorization + verified ownership |

`get_grant_capabilities` returns:
- the cluster ID, name and environment, and whether the bound session is still available;
- the namespace mode (`explicit` or `all`) and allowed namespaces;
- each granted permission with its `apiGroup`, `resource`, canonical `kind` and accepted aliases. It also says whether the permission is `effective` and whether the last discovery snapshot shows the approved API group/version/resource as `served`, `not_served` or `unknown`. RBAC is never pre-checked;
- capabilities, allowed and implicit tools, Explain evidence availability, `expiresAt` and `remainingSeconds`;
- request limits: default page size 50, max page size 100, 64 KiB (`65,536` bytes) per result with lossless grant-bound HMAC pagination cursors, 4 concurrent calls per grant and 8 in total, a 5 s acquire wait and a 5 s per-call deadline.

It never returns tokens, digests, salts, file paths, kubeconfig material, other grants or unshared clusters.

**Supported listable resource kinds (20 kinds).** `list_resources` and `get_resource_summary` support:
- **Workloads**: `pods` (`workloads.pods`), `deployments` (`workloads.deployments`), `statefulsets` (`workloads.statefulsets`), `daemonsets` (`workloads.daemonsets`), `replicasets` (`workloads.replicasets`), `jobs` (`workloads.jobs`), `cronjobs` (`workloads.cronjobs`).
- **Configuration**: `horizontalpodautoscalers` (`configuration.hpa`, `autoscaling/v2`), `poddisruptionbudgets` (`configuration.pdb`, `policy/v1`), `configmaps` (`configuration.configmaps`, `v1` — Biebie Kube reads the `ConfigMap` object inside the desktop process to compute `keyCount`, `binaryKeyCount`, `totalKeys`, and `immutable`, and **never** exports `data`, `binaryData`, key names, or `annotations`).
- **Networking**: `services` (`networking.services`), `ingresses` (`networking.ingresses`, `networking.k8s.io/v1` — no TLS `secretName` or snippet annotations), `endpointslices` (`networking.endpointslices`, `discovery.k8s.io/v1` — aggregate readiness/ports only, no individual endpoint IPs, `nil` readiness preserved as `unknown`), `networkpolicies` (`networking.networkpolicies`, `networking.k8s.io/v1` — rule/selector/peer counts only, no raw CIDRs or selector values; live enforcement is never inferred).
- **Storage**: `persistentvolumeclaims` (`storage.persistentvolumeclaims`), `persistentvolumes` (`storage.persistentvolumes` + `cluster_scoped_inventory`), `storageclasses` (`storage.storageclasses` + `cluster_scoped_inventory`, no `parameters`).
- **Cluster & Namespaces**: `nodes` (`nodes.nodes` + `cluster_scoped_inventory`, no node IPs or host identifiers), `namespaces` (`cluster.namespaces` — explicit namespace grants inspect only their authorized namespaces via individual `GET`s; listing all cluster namespaces requires `cluster.namespaces` **plus** `all_namespaces`; `cluster_scoped_inventory` alone never widens namespace access).
- **Events**: `events` (`events.read`, core `v1`; safe structured fields only, never raw Event messages). Retained Events are observations, not complete incident history.

`namespace: "_all"` is not a supported sentinel and returns `invalid_input`; all-namespace access is represented by the grant's explicit `namespaceScope.mode`.

**Cross-resource reference filtering.** Identifiable references across resources (`Pod` `controlledBy`/`nodeName`, `StatefulSet` `serviceName`, `ReplicaSet`/`Job` `controlledBy`, `HPA` `scaleTargetRef`, `Ingress` `backendServices`, `EndpointSlice` `serviceName`/`targetRefs`/`nodeNames`, `PVC` `volumeName`/`storageClassName`, `PV` `claimRef`/`storageClassName`) are exported only when the grant also authorizes the target kind (and target namespace, such as `PV.claimRef`). Omitted reference fields are listed by category name in `withheldRefs` without disclosing unauthorized names or counts.

**Kind names.** `kind` accepts the plural (`pods`), singular (`pod`), Kind (`Pod`), short name (`po`), `resource.group` (`deployments.apps`) or `group/resource` (`apps/deployments`). Names outside the approved catalogue are rejected rather than guessed, including CRDs whose plural matches a built-in. The cluster must also serve the approved `(apiGroup, version, resource)` for the kind.

**Explain Why evidence.** Permission to explain a resource is not permission to read everything related to it. Each source needs its own grant:

| Source | Requires |
|---|---|
| Events | `observability.events` |
| Child pods (StatefulSet, DaemonSet, Job) | `workloads.pods` |
| Deployment pods | `workloads.pods` + `workloads.replicasets` (the ownership chain runs through ReplicaSets) |
| Controller owners | The owner kind's own permission |
| Pods on a node and their counts | `workloads.pods` + `all_namespaces` |
| Certificate health (CSRs, imported kubelet certificate) — Explain Why only | `cert.health` + `cluster_scoped_inventory` |
| Certificate health report (`get_certificate_health`) | `cert.health.read` + `cluster_scoped_inventory` + tool allowlist; optional `nodes.nodes` for `nodeName` or node fields |
| Node capacity | `nodes.capacity` + `nodes.nodes` + `cluster_scoped_inventory` |
| Pod metrics (`get_resource_metrics`) | `observability.metrics` + `workloads.pods` |

Unauthorized sources are not queried. They appear in `coverage.withheld` and `coverage.sources[].availability = "withheld_by_grant"`. `rootCause` is `identified`, `unknown` or `no_rule_matched`, never a health verdict. Findings carry structured `facts` (`code`/`value`) validated per code; a value that fails validation becomes `[redacted]`, and desktop prose is reported only as `freeTextOmitted: true`. Upstream errors are mapped to fixed messages such as `resource not found`.

`observability.events` and `cert.health` are evidence-only permissions. They feed Explain Why and are never listable through `list_resources`. Direct report access uses **`cert.health.read`** (not auto-granted). Existing grants do not gain new permissions or tools.

### GitOps tools (OI-06)

| Tool | Permissions |
|---|---|
| `get_gitops_status` (Application summaries or resource ownership) | `gitops.argocd` + tool allowlist; ownership mode also requires subject **kind** permission and namespace access |
| `get_gitops_drift` | `gitops.drift` + subject **kind** permission + namespace access; **rejects** `secrets` and `configmaps` |

- `get_gitops_status` has **no `mode` parameter**; passing one is rejected by the schema. The mode follows the arguments:
  - **Application summary:** `{"clusterId": "…"}` (optionally `namespace`).
  - **Ownership:** `{"clusterId": "…", "kind": "deployments", "namespace": "team-a", "name": "web", "expectedUid": "…"}`. `expectedUid` is optional.
- Application lists include only Applications in **authorized Application namespaces** (destination namespace alone does not authorize listing).
- Drift compares against **cached local mirrors only** — MCP never clones, fetches, or runs git network operations. Missing mirror → structured unavailable result.
- HPA attribution in drift explanations requires `configuration.hpa` (otherwise `managedBy` is withheld).

## Limitations & Security Boundaries

- **Same-UID local token visibility**: When a grant has a **Local** credential (`mcp_<uuid>.token`, `0600`), processes running under the same OS user account can read that file until the local credential or grant is revoked. **Remote-only** grants write no local `.token` file.
- **Session-only grants & startup cleanup**: Authorization grants live in memory for the current Biebie Kube session (`desktop_unavailable` when closed). On startup, Biebie Kube acquires an exclusive advisory lock (`instance.lock`) inside its channel-isolated MCP directory (`biebie-kube/mcp` vs `biebie-kube-dev/mcp`) and removes abandoned regular `mcp_<uuid>.token` files left by an ungraceful exit without following symlinks or touching another running instance. An instance that does not hold the lock writes no local credential files and does not publish a bridge endpoint; it can still create remote-only grants.
- **Packaging**: macOS `.app`, Windows NSIS, and Linux deb/rpm/arch include `biebie-kube-mcp`. AppImage and MSIX packaging scripts now stage the helper; **native AppImage/MSIX install verification is still pending** (see [`mcp-release-readiness.md`](./mcp-release-readiness.md)).
- **Release readiness**: Operational Intelligence implementation is frozen at 13 tools. Production release requires the live Grok/HTTPS gates in the release-readiness checklist.