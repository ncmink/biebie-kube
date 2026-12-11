# Biebie Kube — MCP Operational Intelligence Progress

- Date initialized: 2026-11-27
- Last updated: 2026-11-28 (final live HTTPS acceptance; implementation **frozen**)
- Design: [`docs/mcp-operational-intelligence-design.md`](./mcp-operational-intelligence-design.md)
- Plan: [`docs/mcp-operational-intelligence-plan.md`](./mcp-operational-intelligence-plan.md)
- Previous Phase 2 Log: [`docs/mcp-phase2-progress.md`](./mcp-phase2-progress.md)

---

## 1. Phase A & Operational Intelligence Validation Status (P2-7, UX-00..07, `OI-00`, `OI-01`, `OI-02`)

Strict validation policy: **No untested check is marked as passed.**

| Validation Item | Status | Evidence & Notes (2026-11-28) |
|---|---|---|
| **Explicit credential issuance (`Local` / `Remote` / `Dual`)** | **Passed (`OI-00`)** | `TestCredentialIssuanceModesAndCompatibility`, `TestRemoteOnlyGrantLifecycleAndNoTransportEscalation`, and frontend `agentAccess.test.ts`: remote-only grants generate **zero** local secret bytes and **zero** `mcp_<id>.token` files, reject local bridge calls and `McpClientConfig`, and render `Remote` (never `Local + Remote` unless `IssueMcpLocalCredential` is explicitly invoked). |
| **Credential rotation & revocation** | **Passed (Automated + Race)** | `TestRemoteCreateAuthorizeRotateRevoke`, `TestRotationDuringConcurrentRequestsAndDesktopRestartOrphanCleanup`, `TestRemoteOnlyGrantLifecycleAndNoTransportEscalation`, and `TestServiceRemoteCascadeOnGrantRevoke`: per-transport revocation (`RevokeMcpLocalCredential` / `RevokeMcpRemotePublication`) preserves sibling transport; `RevokeGrant` cascades to all credentials; rotation is race-free under concurrent `AuthorizeHTTPBearer`. |
| **Credential & grant expiration** | **Passed (Automated)** | `TestGrantExpirationDuringRequests`, `TestRemoteTTLCappedByGrant`, `TestRemoteExpiredAndUnknownRejected`, and `TestGrantExpiryRevocation`: remote TTL clamped to grant `ExpiresAt`; mid-session expiration immediately rejects both `Authorize` and `RecordByID`. |
| **Loopback & Public HTTPS authorization enforcement** | **Passed (Live + Automated)** | Live probe against running desktop (`127.0.0.1:17890/mcp`): missing token → `401 Unauthorized` (`Cache-Control: no-store`); invalid `Bearer not-a-token` → `401 Unauthorized` (`Cache-Control: no-store`); spoofed `Host: evil.example:17890` → `400 Bad Request`; spoofed `Origin: https://evil.example` → `403 Forbidden`. Local tokens (raw or `rmcp_`-prefixed) rejected on HTTP (`MatchesLocalToken`). |
| **Local `stdio` regression** | **Passed (Live Binary + `-race` Suite)** | Verified rebuilt `biebie-kube-mcp` stdio `initialize` / `tools/list`, symlink & path-traversal rejection (`TestLoadTokenRejectsPathTraversalAndSymlinks`), zero `k8s.io/*` transitive imports (`imports_test.go`), and bridge round-trip. |
| **Desktop restart & abandoned `.token` cleanup** | **Passed (`OI-00`)** | `TestStaleTokenCleanupSafetyAndInstanceLock`, `TestActiveInstancePreservesCredentialsFromSecondStoreAndIsolatesChannels`, `TestSymlinkDirectoryRejectedAndPermissionErrorsHandledSafely`: advisory `instance.lock` (`O_NOFOLLOW` / `FILE_FLAG_OPEN_REPARSE_POINT`) ensures abandoned `mcp_<uuid>.token` files are swept only when no other desktop instance owns the directory, preserving active instance credentials, dev/release isolation, `rmcp_*.meta`, symlinks, and unexpected filenames. Orphaned `rmcp_*.meta` after restart cannot authenticate or rotate and are auto-cleaned. |
| **Release packaging (`darwin:package`)** | **Passed (macOS `.app`) / Partial (Linux AppImage & MSIX)** | `wails3 task darwin:package` verified `bin/biebie-kube.app/Contents/MacOS/{biebie-kube,biebie-kube-mcp}`, ad-hoc codesign, and release (`biebie-kube/mcp`) vs dev (`biebie-kube-dev/mcp`) channel separation. Linux AppImage and Windows MSIX still do not bundle `biebie-kube-mcp`. |
| **Agent Access wizard & theme regression** | **Passed (Automated + Build, `OI-02`)** | Wails TS bindings regenerated (`wails3 generate bindings -ts -i` exposing all 19 listable + 2 evidence-only `McpResourcePermissionID` values while keeping `McpTool` at 5 tools), `npm test` (5/5 tests passing), and `npm run build` (`vue-tsc --noEmit && vite build --mode production`). |
| **OI-00 regression: lock-less instance & secret-free clones** | **Fixed + Passed (`OI-01`)** | `TestLocklessInstanceCannotWriteCredentialFiles`, `TestSecretFreeCloneCannotMutateStoreAuthorization`, `TestExpiredGrantIsNotReturnedForDispatch`. |
| **`get_grant_capabilities`** | **Passed (`OI-01` + `OI-02`)** | `TestGrantCapabilitiesLocalAndRemoteMatchGrantWithoutClusterCalls`, `TestGrantCapabilitiesRefusedForRevokedDisconnectedAndReplacedSessions`, `TestOI02UnsupportedAPIVersionAndShadowingCRDRejection` (reports `discovery: "not_served"` when cluster serves `autoscaling/v1`). |
| **Explain Why sub-permissions** | **Passed (`OI-01`)** | `TestExplainWithFullPermissionsUsesAllAuthorizedSources`, `TestExplainWithPodsWithheldNeverReadsOrNamesChildren`, `TestExplainDeploymentPodsNeedReplicaSetPermission`, `TestExplainWithEventsWithheldContinuesWithAuthorizedEvidence`, `TestExplainNodeIsolationAndCertificateHealthGate`, `TestNarrowGrantNeverReceivesBroaderGrantResults`. |
| **Mid-request revocation & epoch change** | **Passed (`OI-01` + `OI-02`)** | `TestRevocationDuringInvestigationReturnsNothing`, `TestSessionEpochChangeDuringInvestigationReturnsNothing`, `TestOI02RevocationAndEpochChangeDuringResourceCollection` (aborts multi-GET namespace collection on revocation and revokes grant on mid-list `sessionEpoch` change), `TestConcurrentDispatchWithPolicyTogglesAndRevocation` (`-race`). |
| **19-kind golden JSON, redaction & reference authz (`OI-02`)** | **Passed (`OI-02`)** | `TestGoldenJSONStructureForNewKinds` (all 9 new kinds), `TestConfigMapRedactsCredentialsKeysBinaryDataAndLastApplied`, `TestHPAAuthzAwareTargetAndMetricRedaction`, `TestPDBPreservesIntVersusPercentageAndRedactsSelectors`, `TestIngressRedactsTLSSecretSnippetsAndGatesBackendServices`, `TestEndpointSliceRedactsIPsPreservesUnknownReadinessAndGatesRefs`, `TestNetworkPolicyRedactsCIDRsSelectorValuesAndPeerNamespaces`, `TestPVAndStorageClassRedactionAndClaimNamespaceIsolation`, `TestEnrichedExistingKindsPrivacyAndAllowlists`, `TestOversizedAndMaliciousObjectsRemainBoundedAndSanitized`, `TestOI02All19ResourceKindsServiceRedactionAndRecordedActions`. |
| **Namespace isolation & `cluster_scoped_inventory` boundary (`OI-02`)** | **Passed (`OI-02`)** | `TestOI02NamespaceIsolationAndClusterScopedInventoryRules` and `TestOI02ExplicitNamespacePaginationNeverLeaksTotalCount`: `cluster_scoped_inventory` never widens namespace access; restricted grants use individual `GET`s for `rec.Namespaces` only (never `LIST namespaces`) and reject ungranted namespaces before any Kubernetes API call; listing all namespaces requires `cluster.namespaces` + `all_namespaces`. |
| **API group/version/resource verification & cache isolation (`OI-02`)** | **Passed (`OI-02`)** | `TestVerifyServedIdentityRejectsShadowingCRDAndUnsupportedVersion`, `TestResolveCrossVersionAndObjectRef`, `TestOI02UnsupportedAPIVersionAndShadowingCRDRejection`, `TestOI02UnauthorizedRequestsProduceZeroKubeActionsAndCacheIsolation`, `TestOI02LegacyGrantReceivesNoNewlyEnabledPermissions`. |
| **64 KiB payload ceiling, lossless pagination & bound cursors (`OI-02`)** | **Passed (`OI-02`)** | `TestOI02Payload64KiBLimitLosslessPaginationAndBoundCursors`: exercises 120 oversized `Ingress` objects across both `65,536`-byte binary-searched `CursorState.Overflow` truncation and upstream Kubernetes `Continue` tokens with zero skipped/duplicated items, rejecting cross-grant and parameter-tampered cursors before any Kubernetes call. |
| **stdio & Streamable HTTP 5-tool parity (`OI-02`)** | **Passed (`OI-02`)** | `TestOI02SharedFiveToolsParityAcrossStdioAndStreamableHTTP` (exact 5 tools + identical `configmaps`, `ingresses`, and `namespaces` responses across SDK stdio and Streamable HTTP sessions), `TestSDKToolsListAndCall`, `cmd/biebie-kube-mcp` (`imports_test.go` zero `k8s.io/*` imports). |
| **`TestProbeHelperMatchingDataDir` parallel macOS reliability (`OI-02`)** | **Fixed + Passed (`OI-02`)** | Root cause: `fakeHelper` wrote a brand-new `0o700` `#!/bin/sh` script per test into `t.TempDir()`, stalling behind macOS `syspolicyd`/`amfid`/`XProtect` verification during 28-package parallel `go test ./...` runs (and skipping Windows). Fixed deterministically in `internal/mcp/helper_test.go` via `TestMain` env-var intercept on `os.Executable()`, preserving `internal/mcp/helper.go` untouched. Full `go test -count=1 ./...` now passes 100%. |
| **Windows cross-compilation (`GOOS=windows GOARCH=amd64`)** | **Passed (Compile-Only; Not Runtime Validation)** | Cross-compiled `./internal/mcp/... ./internal/incident/... ./internal/resources/... ./cmd/biebie-kube-mcp/...` cleanly on macOS. Disclosed explicitly: cross-compilation verifies Windows API/type buildability only, **not** native Windows runtime execution. |
| **Actual live Grok resource calls (`tools/call`)** | **Pending (External Operator Gate)** | **Not executed in automated environment.** Requires interactive xAI Grok session calling the user's Cloudflare HTTPS tunnel (`https://kube-mcp.biebie.net/mcp`) with an active `rmcp_` bearer against a disposable non-prod cluster. Kept open until independently verified. |

---

## 2. Operational Intelligence Implementation Slices

Per instructions: **Completed through `OI-06` (`OI-06a`..`OI-06f`). Operational Intelligence implementation slice is complete; global release-readiness gates remain partially open (see §4).**

### OI-05 re-verification (2026-11-28, pre–OI-06)

| Check | Result |
|---|---|
| `cluster_scoped_inventory` enforced at grant + dispatch | **Pass** — `AuthorizeCertHealthRead` + grant store opt-in (`TestOI05MissingClusterScopedInventory`) |
| Node identity gated on `nodes.nodes` | **Pass** — `TestOI05NodeIdentityWithheldWithoutNodesPermission`, `TestOI05NodeFilterRequiresNodesPermission` |
| Evidence-only `cert.health` cannot call report tool | **Pass** — `TestOI05EvidenceOnlyCannotCallReportTool` |
| Existing grants unchanged | **Pass** — `TestOI05ExistingGrantGainsNoNewTool` |

### OI-04 validation gate (recorded 2026-11-28)

| Check | Result | Evidence |
|---|---|---|
| Full Go test suite | **Pass** (MCP/certhealth/incident/resources/cmd); **Sandbox fail** on unrelated `biebie-kube` root / `internal/access` / `internal/git` unix-socket bind (`operation not permitted`) | `go test -count=1 ./...` |
| Race (`mcp`, `certhealth`, `incident`, `resources`, `cmd/biebie-kube-mcp`) | **Pass** | `go test -race -count=1 ./internal/mcp/... ./internal/certhealth/... ./internal/incident/... ./internal/resources/... ./cmd/biebie-kube-mcp/...` |
| Shared Desktop + MCP capacity math | **Pass** | `resources.BuildNodeCapacitySnapshot` shared by Desktop + `get_node_capacity` (`capacity.go`, `service_oi04.go`) |
| Init container max semantics | **Pass** | `internal/resources/capacity_test.go` |
| Pod overhead | **Pass** | `capacity_test.go` / `CapacityAccountingNotes` |
| Pod-level resources | **Not scheduler-exact in MCP** | MCP exports `requestAccounting: "incomplete"` when pod list RBAC partial (`service_oi04.go`); no blind headroom |
| Restartable init sidecars | **Same as init max path** | Not separately modeled; accounting uses `max(init, sum(containers))` only |
| Partial collection / RBAC denial | **Pass** | `TestClusterSummaryPodsOnlyNeverListsNodes`, incomplete pod accounting tests |
| Cross-namespace aggregate auth | **Pass** | `get_node_capacity` / summary unscheduled gates (`OI-04` tests) |
| Existing grant compatibility | **Pass** | Catalog expansion tests; no auto new tools/permissions |
| Frontend tests + production build | **Pass** | `npm test` (5/5), `npm run build` |
| Helper dependency isolation | **Pass** | `cmd/biebie-kube-mcp/imports_test.go` |
| Wails bindings | **Pass** | `wails3 generate bindings -ts -i` → `McpToolGetCertificateHealth`, `PermCertHealthRead` |
| Windows cross-compile | **Pass (compile-only)** | `GOOS=windows GOARCH=amd64 go test -c ./cmd/biebie-kube-mcp/` |
| Live Grok gate | **Pending** | External operator only |

### OI-03 regression gate (verified in `OI-04`/`OI-05`, 2026-11-28)

| Check | Status | Notes |
|---|---|---|
| CursorState overflow / grant cursor cap (128) | **Verified** | Unchanged `grant/cursor.go`; OI-02 pagination tests still pass |
| Metrics cache isolation | **Verified** | MCP metrics paths filter by grant namespace; no cross-grant derived cache |
| Event API | **Documented** | Direct reads use **core `v1/events` only**; `events.k8s.io/v1` not implemented in OI-03/04 |
| Evidence vs direct events | **Verified** | `TestEvidenceOnlyGrantCannotDirectListEvents`, `TestEvidenceOnlyEventsDoNotPopulateWarnings` |
| Tool allowlist | **Verified** | New tools not on default grants; wizard opt-in only |

| Slice | Title | New Permissions Enabled | New Tools Registered | Status |
|---|---|---|---|---|
| **Design & Audit** | Phase A/B repository & credential audit, resource allowlists, tool contracts, epistemic rules + security & `OI-02` design amendments | — | — | **Done (2026-11-28)** |
| **`OI-00`** | Explicit transport-matched credential issuance (`Local` / `Remote` / `Dual`), per-credential revocation, policy checks, and instance-locked stale `mcp_*.token` cleanup | — | — | **Done (2026-11-27)** |
| **`OI-01`** | Core hardening (`sanitizeError`, `5s` dispatch timeout, `ExplainScoped` sub-permission gating, structured evidence, `(apiGroup, resource)` alias normalization, shared `tools` registry) + `get_grant_capabilities` | `observability.events`, `cert.health` (**evidence-only**, not listable) | `get_grant_capabilities` | **Done (2026-11-28)** |
| **`OI-02`** | Positive-allowlist projections, authz-aware related references, explicit namespace isolation & lossless pagination across 19 listable resource kinds (5 tools unchanged) | `configuration.hpa`, `configuration.pdb`, `configuration.configmaps`, `networking.ingresses`, `networking.endpointslices`, `networking.networkpolicies`, `storage.persistentvolumes`, `storage.storageclasses`, `cluster.namespaces` | *(None — retains exact 5 tools; enriches `list_resources` & `get_resource_summary`)* | **Done (2026-11-28)** |
| **`OI-03`** | Structured Events, UID-verified Relationships & Live Metrics (`metrics.k8s.io`) | `events.read` + `observability.metrics` *(evidence-only `observability.events` unchanged; no auto-escalation)* | `get_resource_events`, `get_related_resources`, `get_resource_metrics` | **Done (2026-11-28)** |
| **`OI-04`** | Grant-scoped Cluster Summary & Scheduler-accurate Node / GPU Capacity | `nodes.capacity` | `get_cluster_summary`, `get_node_capacity` | **Done (2026-11-28)** |
| **`OI-05`** | Certificate Health & Rotation Semantic Tool | `cert.health.read` *(evidence-only `cert.health` unchanged)* | `get_certificate_health` | **Done (2026-11-28)** |
| **`OI-06`** | Argo CD Status/Ownership & cache-only GitOps drift | `gitops.argocd`, `gitops.drift` | `get_gitops_status`, `get_gitops_drift` | **Done (2026-11-28)** |

---

## 3. Resource Kind Coverage Tracker (20 Target Kinds)

**13 MCP tools** total; **20 listable kinds** unchanged. New GitOps permissions **`gitops.argocd`** and **`gitops.drift`** are opt-in; existing grants gain zero new permissions or tools.

| # | Resource Kind | Permission ID | Projection & Authz Tests | Status |
|---|---|---|---|---|
| 1–10 | `pods`, `deployments`, `statefulsets`, `daemonsets`, `replicasets`, `jobs`, `cronjobs`, `services`, `persistentvolumeclaims`, `nodes` | `workloads.*`, `networking.services`, `storage.persistentvolumeclaims`, `nodes.nodes` | `TestEnrichedExistingKindsPrivacyAndAllowlists`, `TestOI02All19ResourceKindsServiceRedactionAndRecordedActions` | **Implemented + Enriched (`OI-02`)** |
| 11 | `horizontalpodautoscalers` (`autoscaling/v2`) | `configuration.hpa` | `TestHPAAuthzAwareTargetAndMetricRedaction`, `TestGoldenJSONStructureForNewKinds/HorizontalPodAutoscaler` | **Implemented (`OI-02`)** |
| 12 | `poddisruptionbudgets` (`policy/v1`) | `configuration.pdb` | `TestPDBPreservesIntVersusPercentageAndRedactsSelectors`, `TestGoldenJSONStructureForNewKinds/PodDisruptionBudget` | **Implemented (`OI-02`)** |
| 13 | `configmaps` (`v1`, metadata & key counts projected) | `configuration.configmaps` | `TestConfigMapRedactsCredentialsKeysBinaryDataAndLastApplied`, `TestGoldenJSONStructureForNewKinds/ConfigMap` | **Implemented (`OI-02`)** |
| 14 | `ingresses` (`networking.k8s.io/v1`) | `networking.ingresses` | `TestIngressRedactsTLSSecretSnippetsAndGatesBackendServices`, `TestGoldenJSONStructureForNewKinds/Ingress` | **Implemented (`OI-02`)** |
| 15 | `endpointslices` (`discovery.k8s.io/v1`) | `networking.endpointslices` | `TestEndpointSliceRedactsIPsPreservesUnknownReadinessAndGatesRefs`, `TestGoldenJSONStructureForNewKinds/EndpointSlice` | **Implemented (`OI-02`)** |
| 16 | `networkpolicies` (`networking.k8s.io/v1`) | `networking.networkpolicies` | `TestNetworkPolicyRedactsCIDRsSelectorValuesAndPeerNamespaces`, `TestGoldenJSONStructureForNewKinds/NetworkPolicy` | **Implemented (`OI-02`)** |
| 17 | `persistentvolumes` (`v1`, requires `cluster_scoped_inventory`) | `storage.persistentvolumes` | `TestPVAndStorageClassRedactionAndClaimNamespaceIsolation`, `TestGoldenJSONStructureForNewKinds/PersistentVolume` | **Implemented (`OI-02`)** |
| 18 | `storageclasses` (`storage.k8s.io/v1`, requires `cluster_scoped_inventory`) | `storage.storageclasses` | `TestPVAndStorageClassRedactionAndClaimNamespaceIsolation`, `TestGoldenJSONStructureForNewKinds/StorageClass` | **Implemented (`OI-02`)** |
| 19 | `namespaces` (`v1`, explicit namespace isolation) | `cluster.namespaces` | `TestOI02NamespaceIsolationAndClusterScopedInventoryRules`, `TestOI02ExplicitNamespacePaginationNeverLeaksTotalCount`, `TestGoldenJSONStructureForNewKinds/Namespace` | **Implemented (`OI-02`)** |
| 20 | `events` (`v1`) | `events.read` *(direct)* / `observability.events` *(Explain Why evidence-only)* | `TestEvidenceOnlyGrantCannotDirectListEvents`, `TestDirectEventsRejectEvidenceOnly`, safe projection (`event.message` never exported) | **Implemented (`OI-03`)** |

---

## 4. OI-RC validation & release-readiness

Canonical report: [`docs/mcp-release-readiness.md`](./mcp-release-readiness.md).

| Check | Classification | Notes |
|---|---|---|
| `go test -count=1 ./...` (macOS host, unrestricted) | **Verified** | Full suite green; earlier sandbox unix-socket failures were environment-only |
| `go test -race` on mcp/incident/resources/certhealth/argocd/gitops/git/cmd | **Verified** | Pass |
| RC regressions (`TestOIRC*`, `TestOpenCached*`) | **Verified** | 13 tools; GitOps permission split; cache-only mirror |
| Helper isolation / bindings / npm test+build / `git diff --check` | **Verified** | Pass |
| Windows helper cross-compile | **Verified (compile-only)** | Not native runtime |
| AppImage / MSIX helper packaging scripts | **Updated** | Native package build **Not executed** |
| Live stdio / HTTP / HTTPS / Grok | **Pending external operator** / **Not executed** | Checklist in release-readiness §10 |
| **Production-ready declaration** | **No-go** | External + native packaging gates remain |

### OI-RC.1 live-integration correction

The November 28 operator-run Grok smoke successfully called 11 of 13 tools. Both GitOps tools returned “tool not found.” No out-of-grant disclosure, Secret/ConfigMap value, raw manifest leakage, rate limiting, or timeout was observed; that observation is not exhaustive security verification.

D1–D10 are tracked in [`mcp-live-integration-defects.md`](./mcp-live-integration-defects.md). Corrective changes separate current readiness from restart history, reject unsupported `_all`, mark bounded summary counts as lower bounds, describe Events as retained observations, preserve Kubernetes Event type, reserve `stale_epoch` for session mismatch, and make namespace scope explicit. D1 remains unconfirmed pending fresh packaged/transport/Grok discovery using the reported build revision. Production remains **NO-GO**.

### OI-RC.2 correctness and final integration

Live test 2 (direct HTTPS, not the Grok connector) discovered 13 tools and called 12 successfully. `get_gitops_drift` correctly returned `cache_miss`. D2, D3, D4 and D10 were verified on live data, and D1 was resolved server-side. The Grok connector remains blocked by connector configuration and discovery state.

| Item | Classification | Change |
|---|---|---|
| N1 `expectedUid` | Confirmed defect | Drift, explain and GitOps ownership verify UID before lookup/compare and again before export → `resource_identity_mismatch` |
| N2 auth compatibility | Connector limitation | Server 401/no-store verified for all bearer states; static-header guidance in `mcp-setup.md` |
| N3 provenance | Confirmed defect | `build.version`, `channel`, `revision`, `modified`, `registeredToolCount`; unknown when unavailable |
| N4 drift coverage | Confirmed defect + security finding | Availability/coverage/freshness separated; cache-only Git no longer lazy-fetches partial-clone blobs |
| D5 summary | Confirmed defect | Continuation and failed lists → `lower_bound`/`incomplete`; `exactTotal` null unless exact; budget 100 unchanged |
| D6 Events | Clarified | `eventCollection: currently_retained`, `historicalCoverage: unknown`, `subjectIdentity` |
| D7 capacity | Expected data; projection fixed | Capacity fields intact for every authorized combination; usage `not_exposed`; `request_events_access` only when Events withheld |
| D8 severity | Expected; clarified | Type preserved; BackOff → `activeFailure: not_established` |
| D9 termination | Gaps closed | Current/last exit codes and finish times; `unknown` for missing reason; no OOM inference; no messages |

Full record: [`mcp-live-integration-defects.md`](./mcp-live-integration-defects.md). External gates remain separate: Grok connector, packaged stdio, loopback HTTP, AppImage, MSIX, the real cached Git comparison, and operator revocation of any bearer ever exposed in process arguments. Production remains **NO-GO**. Work stops after OI-RC.2.

### OI-RC.3 contract consistency and build provenance

Live test 3 (direct HTTPS) discovered 13 tools; 12 returned successful results. Drift returned `cache_miss`/unavailable, so a real desired-versus-live comparison is still unverified. The build reported version `0.2.24`, revision `unknown`, modified `unknown`, toolCount 13.

| Item | Classification | Change |
|---|---|---|
| N3 provenance (P0) | Confirmed defect (build path) | `-buildvcs=false` stripped VCS data from every Desktop build. Taskfiles now stamp `main.buildRevision`/`main.buildModified` from git; `revisionSource` added; production no longer defaults the version to `0.1.0`. The running dev process is stamped with `HEAD` + `modified=true` |
| N5 capacity coverage | Confirmed defect | Authorized Pending Pod capacity is collected (available/partial); bound Pod → `not_applicable`; withheld only without the grant; no collection widening |
| N6 nonexistent subject | Confirmed defect | `not_found` before ownership/compare; distinct `upstream_forbidden`/`timeout`/`canceled`; no existence disclosure outside the grant |
| N7 `mode` argument | Expected behavior | Never supported; schema rejects it; implicit modes documented |
| Subject UID | Confirmed defect | Omitted = empty string = no assertion; resolved `subject.uid` exported on drift/ownership, including `cache_miss` |
| Summary budget | Naming clarified | `budget {limitPerList, scope, lists, maxObjects}` added; `scanBudgetPerNamespace` kept; limit unchanged |
| D8 BackOff | Expected behavior | Type preserved end to end; no change |
| Cache-only Git | Re-audited | No change; no network fallback |
| Contract matrix | New tests | Identity/existence, 13-tool revoke/epoch, upstream errors, local/HTTP parity |

Validation passed: full Go suite, race suites, frontend, bindings, helper isolation, `git diff --check`. Remaining gates (separate): Grok connector, a clean-commit RC build observed live, live expired/revoked bearers, packaged stdio, packaged loopback HTTP, real cached GitOps comparison, AppImage, MSIX, exhaustive redaction matrix. Production remains **NO-GO**. Work stops after OI-RC.3.

### Release-freeze corrective audit (2026-11-28, bounded)

| Item | Result |
|---|---|
| N8 Explain Pod metrics mislabel | **Fixed** — `GrantScope.Metrics`; deployment/workload sampling; `TestRC3ExplainDeploymentPodMetricsAuthorization` |
| N9 `list_resources` coverage semantics | **Fixed** — `collectionComplete`; `TestRC3ListResourcesCoverageVersusCollectionComplete` |
| N5 / N6 | **Re-verified** (no regression) |
| Smoke procedure | [mcp-smoke-validation.md](./mcp-smoke-validation.md) |
| Git state | Large uncommitted working tree; RC requires clean commit + `modified=false` build (not executed here) |

### Final live HTTPS acceptance (test 4, 2026-11-28)

| Check | Status |
|---|---|
| 13/13 tools callable (HTTPS) | **Live-verified** |
| N8 Explain Pod metrics | **Live-verified** (not mislabeled `withheld_by_grant`) |
| N9 `collectionComplete` | **Live-verified** |
| N1, N5, N6 | **No regression observed** |
| Bad bearer → 401 no-store | **Live-verified** |
| Drift `cache_miss` | **Expected** — not drift validation |
| Clean RC artifact (`modified: false`) | **Not executed** — gate §14 in release-readiness |
| Grok connector | **Pending** |

Implementation complete. External release validation continues separately.

### MCP implementation closure (2026-12-11)

| Item | Status |
|---|---|
| Git baseline | **Accepted** — `aa8cca2` (Option A, no rewrite) |
| macOS RC artifact | **Built** — commit `6ba8217`, `modified=false`, SHAs in [`mcp-release-readiness.md`](./mcp-release-readiness.md) §14 |
| OI-07 / new tools | **Closed** — no further MCP implementation unless release-blocking defect |
| Next track | **AI-00** — AI Infrastructure Intelligence Architecture (separate git worktree) |
