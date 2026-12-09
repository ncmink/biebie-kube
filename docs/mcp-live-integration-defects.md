# MCP Live Integration Defects — OI-RC.1, OI-RC.2 and OI-RC.3

- Last updated: 2026-11-28 (final live HTTPS acceptance; feature frozen)
- Scope: correctness only; frozen at **13 tools** and **20 listable kinds**; no OI-07
- Verdict: development / observe-only pilot **GO WITH CONDITIONS**; production **NO-GO**

Classification used below:

- **Confirmed defect** — reproduced in code or tests, root cause identified, fixed.
- **Expected behavior** — the observed result is the designed contract; at most the projection was clarified.
- **Connector limitation** — outside the Biebie server (client configuration, discovery cache, OAuth fallback).
- **Unverified** — reported but not reproducible from available evidence; needs operator retest.

## Live test history

### Live test 1 (input to OI-RC.1)

Operator-reported Grok connector smoke test: 11 of 13 tools called; both GitOps tools returned "tool not found". No out-of-grant disclosure, Secret/ConfigMap value, raw manifest, rate limiting or timeout was observed.

### Live test 2 (input to OI-RC.2)

Direct HTTPS against the Streamable HTTP endpoint (not through the Grok connector):

| Observation | Classification |
|---|---|
| 13 tools discovered; 12 called successfully | Verified (direct HTTPS only) |
| `get_gitops_drift` returned unavailable / `cache_miss` | Expected behavior (cache-only, mirror not populated). **Not** drift validation |
| No unexpected tool invocation failures | Verified |
| D2, D3, D4, D10 resolved on live data | Verified |
| Server-side GitOps registration (D1) | Verified on the server |
| Grok connector still cannot use the endpoint | Connector limitation (configuration and discovery state); retest pending |
| `get_gitops_drift` ignored `expectedUid` | Confirmed defect → N1 |
| Diagnostics could not prove which binary was tested | Confirmed defect → N3 |
| `cache_miss` reported with complete coverage | Confirmed defect → N4 |
| `mcp-remote` auth errors looked like server rejections | Connector limitation → N2 |

### Live test 3 (input to OI-RC.3)

Direct HTTPS again, after OI-RC.2:

| Observation | Classification |
|---|---|
| 13 tools discovered; 12 returned successful results | Verified (direct HTTPS only) |
| `get_gitops_drift` returned unavailable / `cache_miss` | Expected behavior. A real desired-versus-live comparison is still **unverified** |
| `build`: version `0.2.24`, revision `unknown`, modified `unknown`, toolCount 13 | Confirmed defect → N3 (build path, not the reporter) |
| Pending Pod explain reported capacity as `withheld_by_grant` although `nodes.capacity`, `nodes.nodes` and cluster-scoped inventory were granted | Confirmed defect → N5 |
| Drift on an authorized but nonexistent subject did not report `not_found` | Confirmed defect → N6 |
| `get_gitops_status` rejected a `mode` argument | Expected behavior (never supported) → N7, documented |
| `subject.uid` absent on drift `cache_miss` | Confirmed defect → subject identity (below) |
| `scanBudgetPerNamespace` read as a per-namespace object cap | Confirmed naming defect → summary budget (below) |
| `BackOff` Event reported as `Normal` | Expected behavior → D8 |

All three tests are useful smoke evidence, not exhaustive security verification.

### Live test 4 — final HTTPS acceptance (release freeze)

Direct HTTPS against the Streamable HTTP endpoint after N8/N9 fixes (not through the Grok connector):

| Observation | Classification |
|---|---|
| All **13** MCP tools discovered and **callable** (`tools/call` succeeded for each granted invocation) | **Verified (direct HTTPS only)** |
| N8: Deployment Explain — Pod metrics **not** `withheld_by_grant` when `observability.metrics` + pods granted | **Verified live** — availability reflects **evidence collection** (`available`, `metrics_unavailable`, or `partial`), not merely tool success |
| N9: `list_resources` — `collectionComplete: false` when `truncated: true` / `nextCursor` set | **Verified live** |
| N1 identity, N5 Pending Pod capacity, N6 missing subject | **No regression observed** (live retest) |
| Missing / malformed / unknown bearer | **401** with `Cache-Control: no-store` |
| `get_gitops_drift` without populated mirror | **`cache_miss` / unavailable** — correct; **not** a successful drift comparison |
| GitOps cache-only (`GIT_NO_LAZY_FETCH`, no network fetch) | **Preserved** (no change in this pass) |
| Bearer in desktop/helper process arguments | **Not observed** (operator process listing) |
| Grok connector end-to-end | **Not executed** — separate gate |
| Live expired / revoked bearer on published endpoint | **Not executed** in this pass (automated suite covers lifecycle) |

**Distinction:** a successful `tools/call` does not imply every evidence source is `available`. Explain and aggregate tools still report `withheld_by_grant`, `metrics_unavailable`, `partial`, and `not_applicable` per source when collection or authorization warrants it.

---

## D1 — GitOps tools reported as not found

- Classification: **connector limitation** (server side verified); provenance gap folded into N3.
- Evidence: live test 2 discovered all 13 tools over direct HTTPS. The SDK catalogue and registration tests contain 13.
- Root cause: the client used a stale binary or a cached discovery catalogue. No server registration defect was demonstrated.
- Fix: capabilities expose the registered tool names and count (OI-RC.1), and now also the app version, build channel, VCS revision and modified state (N3).
- Tests: SDK catalogue test, stdio/HTTP parity, `TestRC2BuildProvenanceIsSanitized`.
- Status: **resolved on server**; Grok rediscovery remains an external gate.

## D2 — Ready Pods with large restart history reported healthy

- Classification: confirmed defect (OI-RC.1).
- Fix: Ready/Running Pods with ≥5 cumulative restarts report warning, distinct from active crash loops.
- Status: **fixed; verified on live data in test 2**. Behavior preserved in OI-RC.2.

## D3 — Missing structured workload findings

- Classification: confirmed defect (OI-RC.1).
- Fix: incident rules emit findings for active crash loop, elevated history, OOMKilled, completed and nonzero termination.
- Status: **fixed; verified on live data in test 2**. Behavior preserved.

## D4 — `_all` silently behaved like an empty namespace

- Classification: confirmed defect (OI-RC.1).
- Fix: `_all` is rejected as `invalid_input`.
- Status: **fixed; verified on live data in test 2**. Behavior preserved.

## D5 — Sampled Cluster Summary appeared exact

- Classification: **confirmed defect**. OI-RC.1 fixed the shape only partly.
- Root cause (OI-RC.2): each namespace read one page of 100 but projected it without continuation state. A failed list was rolled up as an exact `0`.
- Fix: `countWorkloadHealth` collects bounded pages (`PageList`, `summaryScanBudget = 100`, unchanged; no extra fan-out). `rollupPages` reports:
  - `collection`: `complete`, `truncated` or `incomplete`
  - `countSemantics`: `exact`, `lower_bound` or `incomplete`
  - `lowerBound`, `remainingPages`, `scanBudgetPerNamespace`
  - `exactTotal`: serialized as `null` unless every page completed

  Truncated or failed lists make summary coverage partial.
- Tests: `TestRC2SummaryRollupCountSemantics` covers:
  - exactly 100 with no continuation
  - 100 with a continuation token
  - multiple namespaces with one truncated
  - multiple namespaces, all complete
  - one list failed
  - nothing collected

  `TestRC2ClusterSummaryTruncatedAndFailedListsAreNotExact` drives the real handler with a continuation token and an RBAC Forbidden response, and asserts `exactTotal: null` on the wire.
- Status: **fixed; automated verification complete**.

## D6 — Retained Events presented as historical coverage

- Classification: confirmed ambiguity; extends OI-RC.1.
- Fix: `get_resource_events` now separates four things:
  - `eventCollection: "currently_retained"` — what `coverage` describes. A complete, empty collection is valid.
  - `historicalCoverage: "unknown"` — always. Biebie cannot observe the Event TTL or what was garbage-collected.
  - `retentionKnown: false` — no retention duration is fabricated.
  - `subjectIdentity` — `uid_verified` (expectedUid matched), `resolved` (UID read) or `unresolved`. The resolved UID is preserved in `subject.uid`; a mismatch fails with `resource_identity_mismatch` before export.
- Tests: `oi03_test.go` (empty retained Events with unknown history, populated UID) and `TestRC2EventSubjectIdentityStates`.
- Status: **fixed; automated verification complete**.

## D7 — Node usage reported `withheld_by_grant`

- Classification: **expected behavior** for the data, plus a **confirmed projection defect** in the labelling. Also a **confirmed defect** in an unrelated recommendation.
- Reproduction: the live test grant (`nodes.capacity` + `nodes.nodes` + `cluster_scoped_inventory`), and the same grant plus all-namespace `pods`.
  - Allocatable capacity, requests, limits, pods used and max pods were all present. No authorized capacity field was withheld.
  - Without all-namespace `pods`, `unscheduledPods` is correctly `withheld_by_grant`.
- Root cause 1: `nodeUsageMetrics` was hardcoded to `withheld_by_grant`. No grant permission unlocks live Node usage in this RC, so the label pointed at a permission that does not exist. It now reads `not_exposed`. No Node live metrics permission was added.
- Root cause 2: `nextStepCodes` mapped any next step containing "event" to `request_events_access`, even when the grant already included Events. Event steps now map to `review_warning_events`. `request_events_access` is emitted only when the report's coverage lists `Events` or `Pod events` as withheld.
- Tests: `TestRC2NodeCapacityFieldsSurviveEveryAuthorizedCombination` and `TestRC2EventsNextStepOnlyRequestsAccessWhenWithheld`. `TestNodeCapacityRequiresCapacityPermission` still requires `nodes.capacity`.
- Status: **fixed; automated verification complete**.

## D8 — Event type and operational severity

- Classification: expected behavior (OI-RC.1 already derived severity from type only); clarified for BackOff.
- Evidence: kubelet emits `BackOff` as `Normal` for image-pull back-off and as `Warning` for restart back-off. Active crash-loop findings come only from current container state (`incident/rules.go`), never from an Event reason.
- Fix: `Event.type` is preserved and `operationalSeverity` still derives from type only (no Normal → Warning rewrite). Back-off reasons carry `activeFailure: "not_established"`, so a BackOff Event is never presented as a confirmed active failure.
- Tests: `TestBackOffEventsKeepTypeAndDoNotClaimActiveFailure` covers Normal BackOff, Warning BackOff, and a Warning non-BackOff Event. Existing tests cover Normal → `info` and unknown type → `unknown`.
- OI-RC.3: the live `Normal` BackOff matches its source type, so it is **expected behavior**, not a defect. `TestRC3EventTypeSurvivesEndToEnd` sends a Normal and a Warning BackOff for the same Pod through `get_resource_events` and confirms `eventType`, `operationalSeverity` (`info` / `warning`) and `activeFailure: not_established` survive unchanged. No code change.
- Status: **fixed; automated verification complete**.

## D9 — Termination classification (and UID error code)

- Classification: confirmed defect (OI-RC.1), with remaining gaps closed in OI-RC.2.
- OI-RC.2 gaps:
  - An empty termination reason exported as an empty string.
  - Current terminated exit codes were not exported.
  - Termination timestamps were not exported at all.
  - `ContainerCannotRun`, `StartError` and `Unknown` collapsed into `other`.
- Fix:
  - Current termination exports `reason`, `exitCode` and `finishedAt`; the previous instance exports `lastTerminationReason`, `lastExitCode` and `lastFinishedAt`.
  - A missing reason is `unknown`, and unapproved reasons are `other`.
  - Termination messages are never read.
  - Exit code 137 with reason `Error` stays `error`; OOMKilled is never inferred.
  - UID mismatch returns `resource_identity_mismatch`, never `stale_epoch` (OI-RC.1; extended by N1).
- Tests: `TestContainerTerminationCategoriesExitCodesAndTimestamps`, which checks that messages and free-text reasons do not leak, plus the OI-RC.1 incident fixtures.
- Status: **fixed; automated verification complete**.

## D10 — `namespaces: []` was ambiguous

- Fix (OI-RC.1): `namespaceScope` with `mode: all|explicit`.
- Status: **fixed; verified on live data in test 2**. Behavior preserved.

---

## N1 (P0) — `expectedUid` ignored by resource tools

- Classification: **confirmed defect**.
- Root cause: `get_gitops_drift`, `explain_resource` and GitOps ownership accepted the subject reference but never compared its UID. A recreated object could be compared or explained under the old identity.
- Fix: `Service.verifySubjectUID` reads the object, checks cancellation and grant validity, then compares UIDs.
  - Drift checks after kind/subject validation and **before** the ownership lookup, cached manifest access and comparison, then again after comparison and before export.
  - Explain and GitOps status check before collection and again before export. Related resources and Events re-verify after collection.
  - A mismatch returns `resource_identity_mismatch`; `stale_epoch` remains reserved for cluster session replacement.
- Tests (JSON-RPC result code, not only HTTP status):
  - `TestRC2ExpectedUIDAcrossResourceTools` — match, mismatch and omitted, across summary, explain, related, GitOps status and drift
  - `TestRC2DriftMismatchStopsBeforeOwnershipLookup`
  - `TestRC2RecreatedResourceIsRejected`
  - `TestRC2MidRequestReplacementDiscardsResult`
- Status: **fixed; automated verification complete**; live retest pending.

## N2 — Authentication compatibility

- Classification: **connector limitation**; server behavior verified correct.
- Direct HTTP evidence (`TestHTTPBearerStatusesAndNoStore`, real `remote.Store` with the real HTTP handler):

| Bearer | Status | `Cache-Control` |
|---|---|---|
| missing | 401 | `no-store` |
| malformed | 401 | `no-store` |
| unknown | 401 | `no-store` |
| expired | 401 | `no-store` |
| revoked | 401 | `no-store` |
| valid | 200 | `no-store` |

  No response echoes the presented bearer.
- Distinction: a server 401 is a plain HTTP rejection. `mcp-remote` reacts to *any* 401 (including a mistyped static header) by attempting OAuth discovery and Dynamic Client Registration. Those OAuth/DCR errors come from the client, not from Biebie. Biebie supports static bearer headers only. OAuth, DCR and automatic renewal are out of scope.
- Configuration: see [`mcp-setup.md`](mcp-setup.md#static-bearer-header-remote-http). Inject the bearer from an environment variable or secret store. Do not expand it into process arguments.
- **Operator action required:** revoke or rotate every remote publication whose bearer was ever passed on a command line (for example `--header "Authorization: Bearer …"` with a literal value). Process arguments are visible to other local users and to process listings. This cannot be done from the repository; use Desktop → MCP → Remote publication → Revoke (or Rotate).
- Status: **server verified**; connector retest pending.

## N3 (P0) — Build provenance

- Classification: **confirmed defect**.
- Fix: `get_grant_capabilities.build` reports:
  - `version`: app version, validated as semver-like
  - `channel`: `development` or `release`, from the build tag
  - `revision`: VCS commit, validated hex, else `unknown`
  - `revisionTime`
  - `modified`: `true`, `false` or `unknown`
  - `goVersion`
  - `registeredToolCount`

  Values come from `runtime/debug.ReadBuildInfo` and existing release metadata. Nothing is fabricated: unavailable fields read `unknown`. No paths, usernames, environment variables or credentials are exported. `serverInfo.version` semantics are unchanged.
- Tests: `TestRC2BuildProvenanceIsSanitized`.
- Binary verification (this session): `go version -m` on a freshly built helper shows `vcs.revision=93b6063082cbf5e7a7a73eacfc3d75d797182b88` (equal to `HEAD`) and `vcs.modified=true`, because OI-RC.2 changes are uncommitted. The binary used in live test 2 predates this field, so its revision **cannot be verified retroactively**. The next live retest must record `build.revision` and `build.modified` from `get_grant_capabilities` and compare them with the tested commit.
- Status (OI-RC.2): reporter fixed; running-binary match left as an operator gate.

### N3 follow-up (OI-RC.3, P0): the reporter was right, the build path stripped VCS data

- Live test 3 still showed revision and modified as `unknown`.
- Root cause:
  - Every Desktop build path passes `-buildvcs=false` (root, darwin, windows and linux Taskfiles). That flag protects Docker cross-builds from git "dubious ownership" failures, so Go never writes `vcs.*`.
  - The helper built with plain `go build` *did* carry VCS data, which is why the OI-RC.2 binary check passed while the Desktop server did not.
  - Separately, production builds defaulted `main.appVersion` to a fabricated `0.1.0` when `APP_VERSION` was unset, and the linux production build never stamped the version at all.
- Evidence: the process running before the change (PID 70789, `bin/biebie-kube.dev.app/Contents/MacOS/biebie-kube`, sha256 `28fbb1f7…2cee`) showed `go version -m` with `-gcflags=all=-l`, CGO and darwin/arm64 build settings, and **no** `vcs.*` entries.
- Fix: a build-time fallback through the existing ldflags metadata, with no new mechanism and `-buildvcs=false` kept.
  - Root `Taskfile.yml` computes `BUILD_REVISION` (`git rev-parse --verify HEAD`) and `BUILD_MODIFIED` (`git status --porcelain`, so untracked files count, as with Go). It passes both as `-X main.buildRevision` / `-X main.buildModified` in the dev and production branches of all three platform Taskfiles.
  - Outside a git checkout both values are empty and the server reports `unknown`.
  - Production stamps `main.appVersion` only when `APP_VERSION` is set (the release CI sets it); otherwise the version reads `unknown`.
- Precedence in `buildCapabilities`:
  - Go's own `vcs.*` data wins (`revisionSource: go_buildinfo`). The task stamp is used only when that is absent (`build_metadata`). Otherwise `unavailable`.
  - Revision must be 7–64 lowercase hex. `modified` is reported only together with a valid revision, and only as `true` or `false`.
  - The new `revisionSource` field is additive.
- Tests: `TestRC3BuildRevisionSourcePrecedence` (7 cases) and `TestRC2BuildProvenanceIsSanitized`.
- Running-binary verification (this session): the dev watcher rebuilt the Desktop app after the change.
  - The running process (PID 4948, started 2026-11-28 17:44:44, `lsof` text mapping `bin/biebie-kube.dev.app/Contents/MacOS/biebie-kube`, sha256 `2d9ef8d1c87bd01935836fb297afbdcdf61e01cbc92eb4f1d8b9e3e038d080b2`) records `-ldflags="-X main.buildRevision=93b6063082cbf5e7a7a73eacfc3d75d797182b88 -X main.buildModified=true"` in `go version -m`.
  - After the final gofmt-only edits the watcher restarted it as PID 18912 (started 17:48:59). `lsof` maps the same path, and the sha256 is identical (`2d9ef8d1…80b2`), so the build is reproducible.
  - That is `HEAD`, and the tree is modified (uncommitted OI-RC.2/RC.3 work). The build *inputs* of the actual running binary are verified. The `get_grant_capabilities` *response* from that process was **not** observed in this session, because that needs an operator grant.
  - Dev builds are not `-trimpath`, so the binary itself contains source paths, as any Go dev build does. No path is exported through MCP diagnostics.
- Release builds: a production build to `/tmp` (`go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -X main.appVersion=0.2.24 -X main.buildRevision=<HEAD> -X main.buildModified=true"`) contains the revision string and no `/Users/…` path.
- **Clean-commit requirement:** an RC or release build used for a readiness verdict must be built from a committed, clean tree, so it reports `modified: false` and its revision identifies exactly what was tested. A build reporting `modified: true` or `unknown` is development evidence only.
- Status: **fixed; build inputs of the running process verified**. Observing `build.revision`/`build.modified` through `get_grant_capabilities` on the live endpoint remains an operator gate.

## N4 — GitOps comparison coverage

- Classification: **confirmed defect**, plus a **security finding**.
- Root cause: drift coverage was hardcoded `complete`, so a `cache_miss` looked like a completed comparison.
- Fix: `GitOpsDriftResult` separates:
  - `requestState` — request completion
  - `comparisonAvailability` — `available` or `unavailable`
  - `coverage.state` — `complete`, `partial` or `unavailable`
  - `search.certainty` — manifest certainty
  - `sourceFreshness` — `pinned_commit`, `cached_ref_unverified` or `not_observed`

  Coverage is `complete` only for a full-SHA pinned revision with an untruncated search. A branch or tag resolved from the local mirror is `cached_ref_unverified` with partial coverage and a withheld `desired_revision: unverified` entry.
- Security finding: partial-clone mirrors (`--filter=blob:none`) lazily fetched missing blobs over the network during cache-only reads. Offline `ls-tree` printed `BAD` sizes for missing blobs, which were silently skipped and reported as "not located".
  - Fix: cache-only Git runs with `GIT_NO_LAZY_FETCH=1` and `-c protocol.allow=never`. A missing blob or unreadable file returns `ErrMirrorIncomplete` (`cache_miss`) instead of a false result.
- Tests:
  - `TestGitOpsDriftCoverageSeparatesAvailabilityFromCompletion` — cache miss, revision not cached, generated, unmanaged/unsupported, exact pinned, stale branch
  - `TestRC2DriftCacheMissIsNotCompleteCoverage`
  - `TestOpenCachedNeverLazyFetchesMissingBlobs`
  - `TestOpenCachedStaleMirrorResolvesOldBranchAndMissesNewCommit`
  - `TestOnlyAFullMatchingCommitIsAPinnedRevision`
  - `TestAnUnreadableFileIsCountedRatherThanForgotten`
- Status: **fixed; automated verification complete**. Real cached comparison is an operator gate (below).
- OI-RC.3 re-audit: every cache-only Git path (`OpenCached`, revision resolution, `ls-tree`, blob reads) still runs with `GIT_NO_LAZY_FETCH=1` and `-c protocol.allow=never`, and returns `ErrMirrorIncomplete` on a missing object. There is no network fallback, clone or fetch. No change.

---

## N5 — Explain capacity coverage for a Pending Pod

- Classification: **confirmed defect**.
- Root cause: for a grant-restricted Explain, `collectPod` labelled node capacity `withheld_by_grant` for *every* Pending Pod, even when the grant held `nodes.capacity` + `nodes.nodes` + `cluster_scoped_inventory`. The incident scope never learned that capacity was authorized, so authorized but uncollected evidence was shown as a missing permission.
- Fix (existing evidence framework, no new collection scope):
  - `GrantScope.NodeCapacity` is set from the existing `authz.AuthorizeNodeCapacity` predicate.
  - A Pending Pod already bound to a node → `not_applicable` (scheduling capacity does not explain it).
  - Unbound, not authorized → `withheld_by_grant`.
  - Unbound, authorized → the same bounded node list and cluster pod accounting that `get_node_capacity` uses.
    - Complete → `available`.
    - Truncated accounting → `partial`.
    - List failure → `unavailable` with an issue.
    - Grant lost mid-collection → `not_collected`.
  - New `SourceAvailability` values `partial`, `not_applicable` and `not_collected`. `partial` and `not_collected` make overall coverage `partial`. The most restrictive state per source wins.
  - No Node live-metrics permission was added. Collection is not widened for unauthorized grants. Namespace listing is never issued.
- Capability semantics now state that "available" means authorized, and per-response coverage reports what was actually collected.
- Tests: `TestRC3ExplainPendingPodCapacityCoverage` covers unbound authorized, not granted, `nodes.capacity` without `nodes.nodes`, bound, incomplete accounting and Forbidden node list. Each case asserts whether nodes were listed.
- Status: **fixed; automated verification complete**.

## N8 — Explain Deployment Pod metrics mislabeled

- Classification: **confirmed defect** (release-freeze audit).
- Root cause: `collectWorkload` called `noteWithheld(SourcePodMetrics)` for every MCP-scoped Explain, ignoring `observability.metrics` and reachable related pods.
- Fix: `GrantScope.Metrics`; workload Explain withholds only when metrics are not granted; when granted, samples related pods with existing `PodMetricsForNamespace` (`available` / `metrics_unavailable` / `partial` / `not_applicable`). Running Pod explain collects metrics on the root pod when authorized.
- Tests: `TestRC3ExplainDeploymentPodMetricsAuthorization`.
- Status: **fixed; automated verification complete; live-verified (test 4)**.

## N9 — `list_resources` `coverage: complete` with `truncated: true`

- Classification: **confirmed contract ambiguity** (not a data-loss bug).
- Root cause: `coverage` described the current page's list operation only; clients read it as full inventory completion.
- Fix: `collectionComplete` on `ListResourcesResult` — `false` whenever `truncated` or a cursor remains. `coverage: complete` still means no partial failures on **this page**.
- Test: `TestRC3ListResourcesCoverageVersusCollectionComplete`.
- Status: **fixed; automated verification complete; live-verified (test 4)**.

## N6 — Authorized nonexistent subject

- Classification: **confirmed defect**.
- Root cause:
  - When `expectedUid` was omitted, drift and ownership skipped the subject read and went straight to ownership lookup and comparison.
  - `sanitizeError` also collapsed Kubernetes NotFound, Forbidden, timeouts and cancellation into `partial`.
- Fix:
  - Drift and ownership now resolve the subject (`Service.resolveSubject`) *after* grant, kind and namespace authorization, and *before* any ownership lookup, cached manifest access or comparison.
  - A missing subject returns `not_found` with no ownership or compare work.
  - Error codes are now distinct: `not_found`, `upstream_forbidden` (Kubernetes RBAC), `timeout`, `canceled`. They are separate from `cache_miss`/unavailable and from grant errors.
  - Messages are unchanged and still never echo upstream text.
- Existence is not disclosed outside the grant: namespace and kind authorization run first, so an existing and a missing object in an ungranted namespace return the identical code and message (`forbidden_scope`).
- Tests: `TestRC3ContractMatrixSubjectIdentityAndExistence` and `TestRC3ContractMatrixUpstreamErrorsStayDistinct`.
- Status: **fixed; automated verification complete**.

## N7 — `get_gitops_status` `mode` argument

- Classification: **expected behavior** (client/schema mismatch). A `mode` parameter was never part of the tool. The SDK schema has `additionalProperties: false`, so it is rejected with a clear validation error that names `mode`, before the handler runs.
- Correct invocation: omit `kind`/`name` for the Application summary, or pass `kind`, `namespace`, `name` (optionally `expectedUid`) for ownership. The tool description now says so explicitly. No parameter was added.
- Test: `TestGitOpsStatusRejectsModeAndDocumentsImplicitModes`.

## Subject identity contract (OI-RC.3)

- `expectedUid` omitted and `expectedUid: ""` are the same: no identity assertion.
- Correct UID → success. Incorrect UID → `resource_identity_mismatch`. A missing subject → `not_found`, which takes precedence over a UID check.
- Recreated object (new UID) with the old UID → `resource_identity_mismatch`.
- Drift and ownership always resolve the subject, re-check the resolved UID after the expensive step (so mid-request replacement is caught even when `expectedUid` is omitted), and export `subject.uid`, including on `cache_miss`.
- Summary, explain, related and events verify when `expectedUid` is set and export the UID read from the object. `get_resource_metrics` samples a namespace and has no subject UID parameter; each sample carries its own UID.
- UIDs are never fabricated: an exported UID is always the one read from the API server in that request.
- N1 behavior is preserved (`TestRC2*` identity tests still pass).

## Cluster Summary scan budget (OI-RC.3)

- Actual scope: `summaryScanBudget` (100) limits **each list call**: one list per kind per granted namespace, or one cluster-wide list per kind for an all-namespaces grant. It was never a per-namespace object total for all-namespaces grants.
- Fix: `scanBudgetPerNamespace` keeps its wire name and value for compatibility. A new `budget` object states `limitPerList`, `scope` (`per_namespace` or `cluster_wide`), `lists` and `maxObjects`. The limit was not raised. Lower bounds, nullable exact totals, truncation and partial coverage are unchanged.
- Test: `TestRC3SummaryBudgetDescribesActualScope`.

## Regression contract matrix (OI-RC.3)

`internal/mcp/oi_rc3_matrix_test.go` reuses the existing harness, real dispatch and real remote store:

- Subject tools (summary, explain, related, events, GitOps status ownership, drift):
  - UID omitted, empty, matching, mismatched
  - Authorized missing subject (including with a UID)
  - Denied namespace, existing vs missing, must be indistinguishable
  - Drift/status must not perform an ownership lookup for a rejected subject
- All 13 tools: revoked grant → `grant_not_found`; replaced session epoch → `stale_epoch`; no data on either. Expiry uses the same `grant_not_found` path (covered by grant and remote store tests).
- Upstream classification: RBAC, cancellation and deadline on summary, drift and status, plus `sanitizeError` redaction of an internal URL.
- Local vs remote HTTP dispatch: identical `OK`/code/message for success, not found, mismatch, denied scope and ownership not found.
- Complete, partial, unsupported and missing evidence are covered by `TestRC3ExplainPendingPodCapacityCoverage`, the OI-RC.2 drift coverage tests and `TestRC3SummaryBudgetDescribesActualScope`.

---

## Real cached Git comparison — operator fixture (not executed)

`cache_miss` alone is **not** drift validation. This was prepared but not run, because it needs an operator-approved disposable repository and cluster. Production repositories and applications must not be used.

1. Create a disposable Git repository containing one Deployment manifest, and a disposable Argo CD Application in a non-production cluster targeting it at a **full commit SHA**.
2. In Desktop, open the GitOps view once so the mirror is populated through the normal workflow.
3. Mint a disposable grant with `gitops.argocd`, `gitops.drift` and `deployments` for that namespace only.
4. Record `get_grant_capabilities.build.revision` and `build.modified`.
5. **Equal state:** call `get_gitops_drift` with the correct `expectedUid`. Expect `comparisonAvailability: available`, `coverage.state: complete`, `sourceFreshness: pinned_commit`, and no drift.
6. **Structural drift:** change `spec.replicas` live (or commit a new SHA and repoint). Expect a structural difference.
7. **Redaction:** add an env value or annotation outside the grant's projection. Confirm it is absent from the output.
8. **Revision selection:** point the Application at a branch instead. Expect `cached_ref_unverified` and partial coverage.
9. **Identity:** call with a wrong `expectedUid`. Expect `resource_identity_mismatch`. Then delete and recreate the Deployment, call with the old UID, and expect the same.
10. **No network:** during steps 5–9, run with outbound network blocked for the Biebie process (or watch with `lsof -i`/`nettop`). Confirm no `git fetch`, `clone` or upload-pack connection occurs.
11. Revoke the grant and delete the disposable Application and repository.

## External gates (kept separate; none claimed passed)

1. Actual Grok connector retest (fresh session, rediscover 13 tools, call both GitOps tools)
2. Packaged stdio helper
3. Loopback HTTP from a packaged app
4. Native AppImage runtime
5. Native MSIX runtime
6. Live expired and revoked bearer checks on the published endpoint (automated HTTP tests pass; not run live)
7. `get_grant_capabilities.build` observed from the live endpoint, showing the tested commit with `modified: false` from a clean-tree RC build
8. Exhaustive redaction matrix on real cluster data

Plus: revocation of any bearer previously exposed in process arguments (N2), and the real cached Git comparison fixture above. `cache_miss` does not count toward drift validation. Do not mutate the shared development cluster without operator approval; use the disposable fixture.

## Automated validation evidence (OI-RC.3)

Environment: macOS Darwin 25.6, unrestricted host execution. Repository `HEAD` `93b6063082cbf5e7a7a73eacfc3d75d797182b88`, working tree **modified** (136 `git status --porcelain` entries, including uncommitted OI-RC.2/RC.3 work and unrelated user changes; nothing committed, pushed or discarded).

- `go test -count=1 ./...` — passed (32 packages, no failures)
- `go test -race -count=1 ./internal/mcp/... ./internal/incident/... ./internal/resources/... ./internal/certhealth/... ./internal/argocd/... ./internal/gitops/... ./internal/git/... ./cmd/...` — passed
- `TestRC3*` — 87 subtests passed, none skipped
- `cd frontend && npm test` — 5/5 passed; `npm run build` — passed
- `wails3 generate bindings -ts -i` — passed (`SourcePartial`, `SourceNotApplicable`, `SourceNotCollected`)
- Helper isolation (`go list -deps ./cmd/biebie-kube-mcp`) — zero Wails, `internal/resources` or `client-go` dependencies
- Windows and Linux helper cross-builds — passed (compile-only)
- `git diff --check` — passed; gofmt clean on all files touched by this RC
- Desktop executable provenance: see N3 follow-up (running PID inspected with `ps`, `lsof`, `shasum` and `go version -m`)

Not executed: packaged stdio, loopback HTTP from a packaged app, public HTTPS retest, Grok retest, AppImage, MSIX, real cached Git comparison, live `get_grant_capabilities` call against the running process.

## Automated validation evidence (OI-RC.2)

## Automated validation evidence (OI-RC.2)

Environment: macOS Darwin 25.6, unrestricted host execution.

- `go test -count=1 ./...` — passed (32 packages, no failures)
- `go test -race -count=1` on mcp/*, incident, resources, certhealth, argocd, gitops, git, `cmd/biebie-kube-mcp` — passed
- `npm test` — 5/5 passed; `npm run build` — passed
- `wails3 generate bindings -ts -i` — passed (`ManifestSearch.revisionPinned`)
- Helper isolation — zero Wails, `internal/resources` or `client-go/kubernetes` dependencies
- Windows and Linux helper cross-builds — passed (compile-only)
- `git diff --check` — passed

Not executed: packaged stdio, running desktop bridge, loopback HTTP, public HTTPS, Grok retest, AppImage, MSIX, real cached Git comparison.
