# Biebie Kube — MCP Operational Intelligence Implementation Plan

- Status: **`OI-00` through `OI-04` Completed — `OI-05`..`OI-06` Awaiting Execution Approval**
- Companion Design: [`docs/mcp-operational-intelligence-design.md`](./mcp-operational-intelligence-design.md)
- Progress Tracker: [`docs/mcp-operational-intelligence-progress.md`](./mcp-operational-intelligence-progress.md)

---

## 1. Guiding Constraints & Mandatory Security Amendments (`OI-01`..`OI-06`)

1. **Reuse, never rebuild**: Every tool and projection wires into existing Go packages (`internal/resources`, `internal/incident`, `internal/certhealth`, `internal/argocd`, `internal/gitops`, `internal/kube`).
2. **Permission truth rule & zero automatic grant expansion**: A permission in `internal/mcp/permissions/catalog.go` may be flipped to `Implemented: true` **only in the same slice** that delivers its positive-allowlist projection, `(apiGroup, resource)` authorization check, and negative-redaction tests. Existing grants hold an immutable permission/tool set and **never** automatically gain newly enabled kinds or tools.
3. **Positive field allowlists & structured evidence over free text**: Exported DTOs construct fresh structs from typed positive allowlists only. Prefer structured enums, condition types, exit codes, replica counts, and mapped `reasonCode`s over arbitrary free-text `.message` strings. **Regex scrubbing (`ScrubMessage`) must never serve as the sole security boundary**; fields capable of carrying arbitrary user/controller text (`ConfigMap.data`, `env`/`args`/`command`, annotations, raw `event.message`, raw `condition.message`, non-structural GitOps scalar diffs, `git` stderr) are structurally omitted.
4. **Sub-permission enforcement & zero unauthorized relationship/aggregate disclosure**: Derived engines (`ExplainScoped`, `Related`, `Ownership`, `Compare`, `get_cluster_summary`, `get_node_capacity`) check grant permissions for every sub-resource (`observability.events`, `workloads.pods`, `workloads.replicasets`, `configuration.hpa`, `cert.health`) and never disclose names, namespaces, or hidden counts of unauthorized resources (`withheld_by_grant` / `unavailable`).
5. **API group + resource-aware checks after alias normalization**: Alias resolution (`"Pod"`, `"po"`, `"ing"`, `"netpol"`, `"hpa"`, etc.) maps to canonical `(apiGroup, resource)` pairs verified against both `rec.Permissions` and the cluster's GVR discovery so third-party CRDs with colliding plural names cannot bypass permissions.
6. **Safe cache isolation & explicit epistemic states**: Shared informer, metrics, certhealth, and git caches must verify `(clusterId, sessionEpoch)` before and after access and enforce per-namespace/per-kind filtering on read. Responses explicitly distinguish `unavailable`, `partial`, `stale`, `withheld_by_grant`, and `unknown` (never treating `unknown` as `healthy` or missing metrics as `0`).
7. **Resource content treated as untrusted data**: Strip control characters, bound string lengths, keep cluster values inside typed JSON fields, and mark returned values as untrusted cluster data in tool descriptions.
8. **Zero helper bloat & no Agent Access UI redesign**: `cmd/biebie-kube-mcp` remains free of `k8s.io/*` imports (`imports_test.go`), and `AgentAccessSettings.vue` is reused without redesign.

---

## 2. Performance & Resource Budgets (Enforced Across All Slices)

| Budget Dimension | Hard Limit | Enforcement Point |
|---|---|---|
| **In-flight calls per grant** | `4` concurrent requests | `grant.Limits.Acquire` (`internal/mcp/grant/limits.go`) |
| **Global MCP concurrency** | `8` concurrent requests (shared across `stdio` + `HTTP`) | `grant.Limits.Acquire` (`internal/mcp/grant/limits.go`) |
| **Per-call execution deadline** | `5s` (`context.WithTimeout` inside `Service.dispatch`; `3.5s` sub-budget for `get_gitops_drift`) | `internal/mcp/service_http.go` |
| **List / Event page size** | Default `50`, max `100` items + HMAC grant-bound cursor | `resources.PageList` / `get_resource_events` |
| **Serialized wire payload** | `64 KiB` (`65,536` bytes) hard ceiling + graceful array truncation (`truncated: true`) before marshalling | `internal/mcp/service.go` (`success()`) |
| **Metrics cache TTL** | `15s` per `(clusterId, namespace)` pod usage cache (`resources/usage.go`) | `internal/resources/usage.go` |
| **Audit ring buffer** | `200` metadata-only records (no payload contents, no secrets) | `internal/mcp/grant/audit.go` |

---

## 3. Sequential Implementation Slices

### Slice `OI-00` — Transport-Matched Credentials & Token Store Hygiene (**Done — 2026-11-27**)

**Goal:** Close the Phase A credential-coupling finding so creating a `Remote HTTP` agent does **not** mint an active local bridge `.token` file on disk, support explicit per-transport credential issuance/revocation, and safely sweep crash-orphaned `mcp_*.token` files when instance ownership is proven.

**Implemented files:**
- `internal/domain/mcp.go`, `internal/domain/mcp_permissions.go` (`McpCredentialMode`, `McpGrantInput.IssueLocalToken *bool`, `McpGrant.HasLocalCredential`, sanitized `McpOverview` cleanup fields)
- `internal/mcp/grant/grant.go`, `store.go`, `cleanup.go`, `lock_unix.go`, `lock_windows.go` (advisory `instance.lock` with `O_NOFOLLOW` / `FILE_FLAG_OPEN_REPARSE_POINT`, symlink-safe `sweepAbandonedTokens`, zero local secret/token file on remote-only grants, secret-free `RecordByID` / `Authorize` clones, constant-time token comparison, atomic `lastAccessUnixNano`, `IssueLocalCredential`, `RevokeLocalCredential`)
- `internal/mcp/service.go`, `service_remote.go`, `service_http.go`, `overview.go`, `service_mcp.go`, `cmd/biebie-kube-mcp/main.go` (policy-gated `IssueLocalCredential`, `RevokeLocalCredential`, `ClientConfig` refusal when `!HasLocalCredential`, `MatchesLocalToken`, symlink-hardened `loadToken`)
- `frontend/src/components/settings/agent/{agentAccessModel.ts,agentAccessController.ts,ConnectAgentWizard.vue,AgentAccessAgentsTab.vue,AgentDetailDrawer.vue}`, `SettingsAgentAccess.vue`, Wails TS bindings, and Go + frontend test suites.

---

### Slice `OI-01` — Core Hardening, `(APIGroup, Resource)` Alias Normalization & `get_grant_capabilities` (**Done — 2026-11-28**)

**As implemented:**
- **OI-00 regressions fixed**: lock-less stores refuse local credential writes (`ErrNotInstanceOwner`), and `core.go` starts the bridge only when the store owns `instance.lock`. `cloneWithoutSecrets` deep-copies the authorization maps.
- **`internal/mcp/authz/identity.go`**: `NormalizeResource(raw) (ResourceIdentity, error)` replaces the planned `(apiGroup, kind, ok)` signature so callers get typed rejection reasons. `VerifyServedIdentity` and `AliasesFor` complete the identity check.
- **`internal/incident/scope.go`, `service.go`, `evidence.go`, `facts.go`, `rules*.go`**: `GrantScope` gates every source before it is queried. Coverage gains `withheld` and per-source `availability`/`observedAt`. Rules emit structured facts. `issueCode` uses typed `apierrors`.
- **`internal/resources/related.go`**: `RelatedScoped` gates owners, ReplicaSets, pods, cluster-wide pod scans and usage metrics by kind before reading.
- **`internal/mcp/export/{explain,dto,summary}.go`**: per-code fact validators, `rootCause`, `freshness`, `sources`, `freeTextOmitted`/`redacted`, validated evidence references, status and container names.
- **`internal/mcp/sanitize.go`**: `sanitizeError` and `failErr` replace every `fail(ErrPartial, err.Error())`.
- **`internal/mcp/capabilities.go`**: `get_grant_capabilities` and the implicit-tool rule. Discovery state comes from the session snapshot (`Manager.APIResources`); no live `DiscoverResources` call is made.
- **`internal/mcp/service.go`, `service_http.go`**: 5 s per-call deadline, post-call liveness check (`grant_revoked`), and a post-call epoch check that also applies to failed responses. Namespaced kinds require a namespace; nodes reject one.
- **`internal/mcp/tools/register.go`**: shared registration for `cmd/biebie-kube-mcp/main.go` and `internal/mcp/httptransport/server.go`.
- **`internal/mcp/permissions/catalog.go`, `internal/domain/*`**: `observability.events` and `cert.health` are enabled as **evidence-only** permissions (never listable). The Explain Why sub-permission tests require them. Their dedicated tools stay in `OI-03` and `OI-05`.
- **Frontend**: `describeMcpTool` label for `get_grant_capabilities`; bindings regenerated.
- **Tests**:
  - `internal/mcp/oi01_test.go` and `oi01_harness_test.go`: a real `cluster.Manager`, resources and incident services over fake typed and dynamic clients that record every API action.
  - `internal/mcp/authz/identity_test.go`, `internal/mcp/export/explain_test.go`, `internal/mcp/tools/register_test.go`, `internal/mcp/grant/ownership_clone_test.go`.
  - An extended `httptransport/sdk_test.go`.

**Goal:** Harden error/explain/cache boundaries, unify stdio + HTTP SDK tool registration, support `(apiGroup, resource)`-aware kind aliases, and ship `get_grant_capabilities`.

**Files to touch:**
- `internal/mcp/service.go`, `service_http.go` (`5s` `context.WithTimeout` in `dispatch`; `sanitizeError(err)` mapping Kubernetes `IsForbidden` / `IsUnauthorized` / `IsTimeout` / `IsNotFound` to safe categorical messages without IAM ARNs or server URLs; pre/post cache `SessionEpoch` verification)
- `internal/incident/service.go` & `internal/mcp/export/explain.go` (gate `collectEvents` on `observability.events`, child `Pods`/`ReplicaSets` on respective workload permissions, node `CSRs`/`ImportedKubeletClient` on `cert.health`, cross-namespace node pods on `AllNamespaces`; export structured finding codes/enums without relying on regex scrubbing of arbitrary free-text messages)
- `internal/mcp/authz/authz.go` (`NormalizeResource(raw string) (apiGroup string, kind domain.Kind, ok bool)` resolving singular/plural/PascalCase/short aliases and checking **both** `APIGroup` and `Resource` against `rec.Permissions` and cluster GVR discovery)
- `internal/mcp/tools/register.go` (shared `client-go`-free SDK tool registration used by both `cmd/biebie-kube-mcp/main.go` and `internal/mcp/httptransport/server.go`, marking cluster values as untrusted data)
- `internal/mcp/capabilities.go` (`get_grant_capabilities` combining grant scope, `permissions.ImplementedSet`, and cluster `DiscoverResources` availability)

**Acceptance criteria:**
- `go test -race ./internal/mcp/... ./internal/incident/... ./cmd/biebie-kube-mcp/...` passes with concurrent `Authorize` + `SetEnabled` stress tests.
- `get_grant_capabilities` works over both `stdio` and `Streamable HTTP`, returning exact allowed namespaces, canonical kinds, aliases, cluster GVR `servedByCluster` flags, capabilities, and remaining TTL.
- Passing `"Pod"`, `"pod"`, or `"Deployment"` to `list_resources`, `get_resource_summary`, or `explain_resource` resolves cleanly to `"pods"` / `"deployments"`.
- `explain_resource` on a grant **without** `observability.events` records `"Events"` in `coverage.withheld` instead of querying Kubernetes Events.

---

### Slice `OI-02` — Extended Resource Coverage (Config, Networking, Storage, Namespace Metadata) — **Completed (2026-11-28)**

**Goal:** Expand `list_resources` and `get_resource_summary` from 10 kinds to 19 listable kinds (all Phase C kinds except `events`, which remains `EvidenceOnly: true` until `OI-03`) while keeping the MCP tool count strictly at five (`get_grant_capabilities`, `list_shared_clusters`, `list_resources`, `get_resource_summary`, `explain_resource`).

**Mandatory `OI-02` sub-slices (executed sequentially `OI-02a` → `OI-02f`):**
- **`OI-02a` — Shared authorization-aware projection & pagination contracts**:
  - `export.ProjectionScope` reusing `authz` (`NormalizeResource`, `ResolveKindRef`, `AuthorizeKind`, `VerifyServedIdentity`, `rec.NamespaceAllowed`) with deny-by-default cross-resource reference filtering and deduplicated `withheldRefs` indicators (never querying unauthorized target objects, never leaking names or counts).
  - Pagination & cursor hardening: default page size `50`, max `100`, `65,536`-byte ceiling with lossless array truncation (`Cursors` buffers unreturned overflow items / explicit namespace offset so truncated pages **never** skip authorized items, and HMAC-binds `grantId`, `clusterId`, `sessionEpoch`, canonical `(apiGroup, resource)`, namespace scope, and query parameters without exposing counts of unauthorized items).
- **`OI-02b` — Configuration resources (`horizontalpodautoscalers`, `poddisruptionbudgets`, `configmaps`)**:
  - `HPA`: replica bounds/status, typed `metricsSummary`, `AbleToScale`/`ScalingActive`/`ScalingLimited` conditions (`type`/`status`/`reason` only, never `.message` or external metric query credentials), and authorization-gated `scaleTargetRef`.
  - `PDB`: `minAvailable` & `maxUnavailable` preserving integer vs. percentage semantics, `currentHealthy`, `desiredHealthy`, `disruptionsAllowed`, `expectedPods`; raw selector expressions omitted.
  - `ConfigMap`: metadata & key counts only (`keyCount`, `binaryKeyCount`, `totalKeys`, `immutable`); `data`, `binaryData`, key names, and `annotations` (`last-applied-configuration`) never exported. Documented accurately that the desktop fetches standard `v1/ConfigMap` objects internally via dynamic client to count keys (`PartialObjectMetadata` does not include `.data`/`.binaryData`).
- **`OI-02c` — Networking resources (`ingresses`, `endpointslices`, `networkpolicies`)**:
  - `Ingress`: validated `ingressClassName`, bounded DNS `hosts` (max 20), `tlsConfigured` & `tlsHostCount` (**never** `spec.tls[*].secretName`), `loadBalancerAllocated`, and `networking.services`-gated `backendServices` (no annotations or snippets).
  - `EndpointSlice`: `addressType`, `endpointsSummary` preserving `nil` readiness as `unknown` (never coerced to `false` or healthy), safe `ports`, no individual endpoint IP addresses, and authorization-gated `serviceName`, `targetRefs`, and `nodeNames`.
  - `NetworkPolicy`: `policyTypes`, bounded `podSelector` counts (`matchesAll`, `matchLabelCount`, `matchExpressionCount`), `ingressRuleCount`, `egressRuleCount`, and peer-type counts without raw CIDRs, selector values, peer namespace names, or inferred connectivity claims.
- **`OI-02d` — Storage & Namespace resources (`persistentvolumes`, `storageclasses`, `namespaces`)**:
  - `PersistentVolume`: requires `storage.persistentvolumes` + `cluster_scoped_inventory`; exports `phase`, `capacityStorage`, `accessModes`, `reclaimPolicy`, `volumeMode`, `storage.storageclasses`-gated `storageClassName`, and `claimRef` gated on **both** `storage.persistentvolumeclaims` **and** `rec.NamespaceAllowed(claimNamespace)` (never CSI `volumeHandle`/`volumeAttributes`, NFS servers, or secretRef names).
  - `StorageClass`: requires `storage.storageclasses` + `cluster_scoped_inventory`; exports `provisioner`, `reclaimPolicy`, `volumeBindingMode`, `allowVolumeExpansion`, `isDefault` (**never** `parameters` or arbitrary annotations).
  - `Namespace`: requires `cluster.namespaces`; **`cluster_scoped_inventory` never authorizes all namespaces**. Explicit namespace grants (`!rec.AllNamespaces`) may inspect **only** `rec.Namespaces` via individual `GET`s (both `get_resource_summary` and `list_resources`), rejecting ungranted namespaces before any Kubernetes API call. Listing all `Namespace` objects requires `cluster.namespaces` **plus** `all_namespaces`.
- **`OI-02e` — Enrich existing 10 resource kinds safely**:
  - Enrich `pods`, `deployments`, `statefulsets`, `daemonsets`, `replicasets`, `jobs`, `cronjobs`, `services`, `persistentvolumeclaims`, and `nodes` using typed `details` / backward-compatible `ResourceSummary` fields while gating every relationship (`Pod.controlledBy`/`nodeName`, `StatefulSet.serviceName`, `ReplicaSet`/`Job.controlledBy`, `PVC.volumeName`/`storageClassName`) on target authorization so existing grants suffer zero privacy regression.
- **`OI-02f` — Permission catalogue & Agent Access verification**:
  - Flip the 9 new permissions to `Implemented: true` in `internal/mcp/permissions/catalog.go` only after projections and tests are in place; regenerate Wails TS bindings; verify existing grants gain zero new permissions or tools, `cluster.namespaces` stays distinct from `all_namespaces`, `observability.events` and `cert.health` remain `EvidenceOnly: true`, and total MCP tool count stays `5`.

**New permissions enabled (`Implemented: true`):**
- `configuration.hpa` (`horizontalpodautoscalers`)
- `configuration.pdb` (`poddisruptionbudgets`)
- `configuration.configmaps` (`configmaps` — **metadata & key counts projected only; full object read stays inside desktop**)
- `networking.ingresses` (`ingresses` — **TLS secret names withheld; backend services gated on `networking.services`**)
- `networking.endpointslices` (`endpointslices` — **no endpoint IPs; `serviceName`/`targetRef`/`nodeName` gated**)
- `networking.networkpolicies` (`networkpolicies` — **counts & policy types only; no CIDRs or selector values**)
- `storage.persistentvolumes` (`persistentvolumes` — requires `cluster_scoped_inventory`; **`claimRef` gated on `storage.persistentvolumeclaims` + allowed namespace**)
- `storage.storageclasses` (`storageclasses` — requires `cluster_scoped_inventory`; **`parameters` map omitted**)
- `cluster.namespaces` (`namespaces` — explicit grants issue individual `GET`s for `rec.Namespaces` only; cluster-wide list requires `all_namespaces`, **never** `cluster_scoped_inventory` alone)

**Future evidence-only migration note (`OI-03` & `OI-05`, design-only in `OI-02`):**
- `observability.events` and `cert.health` remain `EvidenceOnly: true` in `OI-02`. When `OI-03` and `OI-05` add direct-read tools, existing grants holding an evidence-only permission must **never** automatically escalate to direct-read authorization; direct reads will require explicit direct-read user authorization and tool allowlisting under immutable grant semantics.

**Files touched (`OI-02`):**
- `internal/mcp/helper_test.go` (deterministic `TestMain` + `os.Executable()` probe fixture fixing macOS parallel `TestProbeHelperMatchingDataDir` timeout)
- `internal/domain/mcp_permissions.go`, `internal/mcp/permissions/catalog.go`, `internal/mcp/permissions/catalog_test.go`
- `internal/mcp/authz/authz.go`, `internal/mcp/authz/identity.go`, `internal/mcp/authz/identity_test.go`
- `internal/mcp/grant/cursor.go`
- `internal/mcp/export/dto.go`, `scope.go`, `validate.go`, `summary.go`, `summary_workloads.go`, `summary_config.go`, `summary_network.go`, `summary_storage.go`, `kinds.go`, `reasons.go`, `oi02_summary_test.go`
- `internal/mcp/service.go`, `pagination.go`, `capabilities.go`, `sanitize.go`, `internal/mcp/httptransport/server.go`, `internal/mcp/tools/register.go`, `oi01_harness_test.go`, `oi02_test.go`
- `internal/resources/render.go`, `internal/incident/service.go`
- `frontend/bindings/...` (Wails TS bindings for new `McpResourcePermissionID` constants) + `frontend/src/components/settings/agent/agentAccess.test.ts`

**Acceptance criteria:**
- Golden JSON, negative-redaction, and recorded API-action tests verify that:
  - A `ConfigMap` containing `DATABASE_URL=postgres://admin:secret@...` in `data`, sensitive key names, and `kubectl.kubernetes.io/last-applied-configuration` in `annotations` exports **zero** occurrences of `"postgres"`, `"secret"`, or `"DATABASE_URL"` (only `keyCount`, `binaryKeyCount`, `totalKeys`, `immutable`).
  - An `Ingress` with `spec.tls[0].secretName = "prod-wildcard-tls"` exports `tlsConfigured: true` and **never** exports `"prod-wildcard-tls"`, and withholds `backendServices` when `networking.services` is not granted.
  - A `PersistentVolume` bound to `secret-tenant/db-pvc` accessed by a grant scoped to `payments` (or without `storage.persistentvolumeclaims`) omits `claimRef`, records `"claimRef"` in `withheldRefs`, and **never** exports `"secret-tenant"` or `"db-pvc"`.
  - A grant scoped to `["payments"]` with `cluster.namespaces` (even when `cluster_scoped_inventory` is also enabled!) calling `list_resources(kind="namespaces")` issues only `GET namespaces/payments` — never `LIST namespaces` — and rejects `get_resource_summary(kind="namespaces", name="team-b")` before any Kubernetes API call.
  - Truncated or paginated `list_resources` calls never skip authorized items, stay within `65,536` bytes, and bind cursors to `(grantId, clusterId, sessionEpoch, apiGroup, resource, namespaceScope, queryParams)`.

---

### Slice `OI-03` — Events, Relationships & Live Metrics (`get_resource_events`, `get_related_resources`, `get_resource_metrics`)

**Goal:** Expose safe Events (`list_resources(kind="events")` + `get_resource_events`), controller/selector graph traversal (`get_related_resources`), and live `metrics.k8s.io` telemetry (`get_resource_metrics`).

**New permissions enabled (`Implemented: true`):**
- Direct-read Events permission (distinct from pre-existing `EvidenceOnly` `observability.events` grants so grants issued before `OI-03` never automatically escalate to direct event listing)
- `observability.metrics` (`Pod & Node resource metrics`)

**Files to touch:**
- `internal/mcp/permissions/catalog.go`, `internal/mcp/authz/authz.go`
- `internal/mcp/export/events.go`, `related.go`, `metrics.go`
- `internal/resources/usage.go` / `metrics.go` (structured `PodResourceMetrics` / `NodeResourceMetrics` helper preserving `*int64` nullable usage vs spec requests/limits and `Timestamp`/`Window` without altering existing UI `usageFor` callers)
- `internal/mcp/service_semantic.go` & `internal/mcp/tools/register.go`

**Acceptance criteria:**
- Events involving `Secret` or any ungranted `(apiGroup, resource)` / namespace are dropped before projection; structured `reasonCode` + bounded CamelCase `reason` are exported without relying on regex scrubbing of arbitrary free-text `event.message`.
- `get_related_resources` on a `Deployment` with `workloads.deployments` + `workloads.pods` (but **without** `workloads.replicasets`) returns the `Pods` group and marks `replicasets` in `coverage.withheld` without leaking ReplicaSet names.
- `get_related_resources` on a `Node` under a grant scoped to namespace `payments` returns **only** pods in `payments` and sets `coverage.state = "partial"`.
- When `client.Metrics == nil` or `metrics.k8s.io` fails, `get_resource_metrics` returns `metricsState: "unavailable"` and `cpuUsedMilli: null`, **never `0`**.

---

### Slice `OI-04` — Cluster Summary & Node Capacity / GPU Headroom (`get_cluster_summary`, `get_node_capacity`)

**Goal:** Expose grant-scoped cluster posture (`get_cluster_summary`) and scheduler-accurate node/GPU capacity (`get_node_capacity`).

**New permissions enabled (`Implemented: true`):**
- `nodes.capacity` (`Node capacity & GPU headroom`, cluster-scoped, requires `cluster_scoped_inventory`)

**Files to touch:**
- `internal/resources/capacity.go` (export reusable `NodeCapacitySnapshot` helper sharing exact `nodeCapacity` + `gpu` math with `Overview()`)
- `internal/mcp/export/capacity.go`, `cluster_summary.go`
- `internal/mcp/service_semantic.go`, `internal/mcp/tools/register.go`

**Acceptance criteria:**
- `get_cluster_summary` called with a single-namespace grant (`namespaces: ["payments"]`, `workloads.pods` only) queries **only** `payments` pods—never cluster-wide pods, nodes, or other namespaces—and explicitly marks `nodes`, `metrics`, and ungranted workload kinds in `coverage.withheld`.
- `get_node_capacity` requires `nodes.capacity` + `nodes.nodes` + `cluster_scoped_inventory`, reports exact CPU, memory, pod-slot, and extended GPU (`nvidia.com/gpu`, etc.) allocatable vs. requested vs. nullable live usage, and leaks **zero** pod names from ungranted namespaces.

---

### Slice `OI-05` — Certificate Health Semantic Tool (`get_certificate_health`) — **Done (2026-11-28)**

**Shipped:** `cert.health.read` permission, `get_certificate_health` (11th tool), `internal/mcp/export/certhealth.go` allowlisted projection, `core.certhealth` wired into `mcp.Service`, Agent Access wizard + activity label **Reviewed certificate health**.

**Acceptance (verified):**
- Requires `cert.health.read` + `cluster_scoped_inventory` + tool allowlist; evidence-only `cert.health` cannot call the tool; grant creation rejects `cert.health.read` without cluster-scoped opt-in.
- `nodes.nodes` required before `nodeName` filter or exported node identity (`TestOI05NodeFilterRequiresNodesPermission`, `TestOI05NodeIdentityWithheldWithoutNodesPermission`).
- Provider-managed / proxy / stale / unknown semantics preserved from `certhealth.Service.Report` (§15 `certificate-health-design.md`).
- Privacy fixture: `TestCertHealthFromReportPrivacyAllowlist`.

---

### Slice `OI-06` — GitOps Status & cache-only Drift — **Done (2026-11-28)**

**Shipped:**
- Permissions **`gitops.argocd`** (`get_gitops_status`) and **`gitops.drift`** (`get_gitops_drift`) — separate consents; not auto-granted.
- Application summary filters **Application namespace only** (never destination-only inclusion).
- Ownership mode via `argocd.Service.Ownership`; Application identity withheld when Application namespace is outside grant (`applicationWithheld`).
- Drift via `gitops.CompareWithOptions{CacheOnly:true}` + **3.5s** sub-budget; no clone/fetch on MCP path (`git.Cache.OpenCached`).
- Projections: `internal/mcp/export/gitops.go` (no raw YAML/git stderr; scalar allowlist; 50 diff cap).
- Agent Access: wizard + activity **Reviewed GitOps status** / **Compared GitOps drift**.

**Verified:** `go test -race` on MCP/argocd/gitops/cmd; `export/gitops_test.go`; `oi06_test.go`; `npm test` + `npm run build`.

---

## 4. Global Acceptance Gate (Before Closing Operational Intelligence Track)

1. `go test -race ./internal/mcp/... ./internal/incident/... ./internal/resources/... ./internal/certhealth/... ./internal/argocd/... ./internal/gitops/... ./cmd/biebie-kube-mcp/...` — **100% green**.
2. `cmd/biebie-kube-mcp/imports_test.go` — **0 `k8s.io/*` transitive imports** in the stdio helper binary.
3. Redaction test suite covering every one of the 20 resource kinds + all 9 semantic tools verifying **zero leakage** of:
   - Secret names or values
   - `ConfigMap` values (`data` / `binaryData`)
   - Container `env` / `command` / `args`
   - Raw `metadata.annotations` (`last-applied-configuration`)
   - Cross-namespace pod/PVC/application names outside `rec.Namespaces`
   - Raw `client-go` RBAC usernames/ARNs or `git` stderr
4. Live Streamable HTTP SDK integration test (`httptransport/server_test.go`) exercising `initialize` → `tools/list` (all 13 tools) → `get_grant_capabilities` → `list_resources` → `get_related_resources` → `get_cluster_summary` → `401` on revoked bearer.
5. External operator smoke test: Live Grok connector calling `get_grant_capabilities` and `get_cluster_summary` over the user's HTTPS tunnel on a disposable non-prod cluster.
