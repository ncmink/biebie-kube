# MCP Operational Intelligence — Release Readiness (OI-RC)

- Date: 2026-12-11 (MCP baseline accepted; macOS RC artifact recorded)
- **Implementation baseline (Option A):** git `aa8cca2edfd29316a10d03b4ed0abf696ff30bb5` — frozen at 13 tools / 20 kinds; no history rewrite
- Scope: OI-00 … OI-06 implementation freeze, OI-RC.1 corrective stabilization, OI-RC.2 correctness and final integration, OI-RC.3 contract consistency and build provenance
- Feature freeze: **13 tools, 20 listable kinds; no OI-07**, no new MCP tools, no mutations, no GPU/DRA/llm-d/Rollouts/OAuth/Tobiro P3/biebie-protocol changes

## 1. Verdict

| Question | Answer |
|---|---|
| Implementation track complete? | **Yes** (OI-00 … OI-06) |
| Automated security & unit gates for MCP/OI packages? | **Yes — Verified** |
| Full repository `go test ./...` on macOS host (non-sandbox)? | **Verified** (2026-11-28) |
| Live HTTPS contract (tests 2–4)? | **Test 4: all 13 tools callable; N8/N9 live-verified; N1/N5/N6 no regression; 401/no-store for bad bearer; drift `cache_miss` not counted as comparison** (direct HTTPS; not Grok) |
| Live Grok smoke? | **Test 1 (Grok): 11/13 called; GitOps “tool not found”. Grok connector still **not verified** after test 4** |
| Running binary matches clean RC revision? | **Partially demonstrated (2026-12-11)** — packaged `.app` built from clean tree `6ba8217` with `buildModified=false` and stamped revision `6ba8217` (see §14). Live `get_grant_capabilities` **not observed** (no local grant token in production data dir). |
| Linux AppImage / Windows MSIX helper bundling in pipeline? | **Packaging scripts updated; native package build Not executed on this host** |
| **Production-ready declaration?** | **No-go until external live gates and native AppImage/MSIX verification complete** |

**Go / No-go:** development / observe-only pilot **GO WITH CONDITIONS**; production **NO-GO**. The observed absence of leakage is not exhaustive security proof. Do not market as production-ready while corrective Grok/transport retests and native AppImage/MSIX runtime gates remain open.

## 2. Complete tool catalogue (13)

| # | Tool | Primary permission(s) | Notes |
|---|---|---|---|
| 1 | `get_grant_capabilities` | Implicit | No cluster reads |
| 2 | `list_shared_clusters` | Grant scope | Grant metadata only |
| 3 | `list_resources` | Listable kind permission | 20 kinds |
| 4 | `get_resource_summary` | Kind permission | Allowlisted projection |
| 5 | `explain_resource` | Kind + evidence sub-permissions | Evidence-only sources gated |
| 6 | `get_related_resources` | Kind + related kinds | Authz-aware refs |
| 7 | `get_resource_events` | `events.read` | Not `observability.events` |
| 8 | `get_resource_metrics` | `observability.metrics` + pods | Live metrics.k8s.io |
| 9 | `get_cluster_summary` | Grant-scoped kinds | No blind Overview |
| 10 | `get_node_capacity` | `nodes.capacity` + `nodes.nodes` + CSI | Shared Desktop math |
| 11 | `get_certificate_health` | `cert.health.read` + CSI | Not evidence-only `cert.health` |
| 12 | `get_gitops_status` | `gitops.argocd` | App NS ≠ destination NS |
| 13 | `get_gitops_drift` | `gitops.drift` + subject kind | Cache-only; no Secret/ConfigMap |

CSI = `cluster_scoped_inventory`.

## 3. Permission matrix (grantable)

### Listable resource kinds (20)

`workloads.*` (7), `networking.services|ingresses|endpointslices|networkpolicies`, `configuration.configmaps|hpa|pdb`, `storage.persistentvolumeclaims|persistentvolumes|storageclasses`, `nodes.nodes`, `cluster.namespaces`, `events.read`.

### Evidence-only (Explain Why; never listable)

- `observability.events`
- `cert.health`

### Direct / aggregate (not listable kinds)

- `observability.metrics`
- `nodes.capacity`
- `cert.health.read`
- `gitops.argocd`
- `gitops.drift`

### Planned / unimplemented (must stay unavailable)

- `delivery.rollouts`, `gpu.devices`

### Compatibility

Existing grants store immutable permission and tool snapshots. Catalogue expansion **never** auto-adds permissions or tools.

## 4. Resource coverage

All **20** listable kinds have positive-allowlist projections and authorization tests under OI-02/OI-03 (see `docs/mcp-operational-intelligence-progress.md` §3).

## 5. Security invariants

1. Default deny; grant contract v2.
2. Namespace isolation; `cluster_scoped_inventory` never widens namespaces.
3. Evidence-only ≠ direct-read (`events`, `cert.health`).
4. Cross-resource references require target authorization (`withheldRefs`).
5. Aggregates that need all pods require explicit consent (`nodes.capacity`, etc.).
6. Positive field allowlists — not regex-only scrubbing.
7. No Secret values, ConfigMap data, PEM/keys, repo userinfo, raw YAML, git stderr, or arbitrary upstream errors in MCP payloads.
8. 64 KiB response ceiling; 5 s request timeout; 3.5 s GitOps sub-budget.
9. Concurrent limits: 4/grant, 8/global.
10. Metadata-only audit; cursor HMAC bound to grant/session.
11. Cache/result isolation by grant; revoke/expire/epoch invalidates mid-flight.
12. GitOps drift is **cache-only** (`git.Cache.OpenCached`); no MCP-initiated clone/fetch, and no partial-clone lazy blob fetch (`GIT_NO_LAZY_FETCH=1`, `protocol.allow=never`). Missing blobs yield `cache_miss`, never a silent "not located".
14. Resource-specific tools honor `expectedUid`: `resource_identity_mismatch` before any lookup/compare and again before export; `stale_epoch` is reserved for session replacement.
13. Unknown ownership is never treated as unmanaged for mutation guidance (Desktop policy preserved; MCP is read-only).

## 6. Supported platforms (honest)

| Platform / package | Helper bundled | Runtime MCP verified |
|---|---|---|
| macOS `.app` (darwin:package) | **Yes** | **Verified (2026-12-11):** `darwin:package` `APP_VERSION=0.2.24`; bundled helper; release `--print-data-dir` → `~/Library/Application Support/biebie-kube/mcp`; Desktop running from packaged path confirmed before quit |
| Windows NSIS | **Yes** | **Not executed** (native Windows) — compile-only cross-build Verified |
| Windows MSIX | **Pipeline updated** to stage `biebie-kube-mcp.exe` | **Not executed** — requires Windows `makeappx` / msix tooling |
| Linux deb/rpm/arch (nfpm) | **Yes** | **Not executed** on this host |
| Linux AppImage | **Pipeline updated** (`HELPER_BINARY` → `usr/bin/biebie-kube-mcp`) | **Not executed** — requires Linux AppImage build host |

Cross-compilation ≠ native runtime verification.

## 7. Known limitations

- The Grok connector has not yet completed a session against the server. Live test 2 used direct HTTPS. D1 is resolved server-side; Grok discovery is a connector limitation pending retest.
- D2, D3, D4 and D10 were verified on live data in test 2. D5–D9 and N1–N4 are fixed with automated evidence only; see [`mcp-live-integration-defects.md`](./mcp-live-integration-defects.md).
- `get_gitops_drift` has only been observed returning `cache_miss` live. A real cached comparison has **not** been validated (operator fixture prepared).
- Remote auth is static bearer only. `mcp-remote` turns any 401 into OAuth/DCR fallback errors (client behavior, not a server defect).
- Event history is never claimed: `historicalCoverage` is always `unknown`.
- Public HTTPS tunnel smoke not re-run in this RC.
- AppImage/MSIX packages not built/installed on native targets in this session.
- GitOps drift requires a pre-existing Desktop-populated mirror; MCP will not warm caches.
- Helm/Kustomize/CMP remain `unavailable` / `generated` (by design).
- `events.k8s.io/v1` not implemented (core `v1/events` only).
- Node capacity MCP does not expose live node usage (`nodeUsageMetrics: "not_exposed"`; no permission unlocks it in this release). Capacity, requests and limits are exported.

## 8. Validation evidence (this RC)

Environment: macOS Darwin 25.6, host network/filesystem unrestricted for suite runs (agent previously saw sandbox unix-socket failures; full suite re-run with unrestricted permissions).

| Check | Classification | Evidence |
|---|---|---|
| `go test -count=1 ./...` | **Verified** | All packages `ok` including `biebie-kube`, `internal/access`, `internal/git` |
| `go test -race -count=1` on mcp/incident/resources/certhealth/argocd/gitops/git/cmd | **Verified** | Pass |
| Helper `imports_test.go` / `go test ./cmd/biebie-kube-mcp` | **Verified** | Pass |
| `TestOIRCThirteenToolsRegistered` | **Verified** | 13 tools SDK list |
| `TestOIRCGitOpsPermissionsIndependent` | **Verified** | status ≠ drift |
| `TestOpenCached*` | **Verified** | missing mirror + no-fetch after origin remove |
| OI-02…OI-06 redaction/authz suites | **Verified** | Existing tests still pass under race |
| `npm test` / `npm run build` | **Verified** | 5/5; production build |
| `wails3 generate bindings -ts -i` | **Verified** | 13 tools + GitOps perms in bindings |
| `git diff --check` | **Verified** | Clean |
| Windows `GOOS=windows go test -c ./cmd/biebie-kube-mcp` | **Verified (compile-only)** | Success |
| Packaged stdio with live grant | **Not executed** | Packaged helper rejects missing token cleanly; no `mcp_*.token` in production data dir |
| Loopback Streamable HTTP live | **Not executed** | Packaged desktop started with remote transport **disabled** (no loopback listener) |
| Public HTTPS tunnel | **Pending external operator** | — |
| Grok connector | **Failed / corrective retest pending** | Operator: 11/13 successful; GitOps tools “tool not found”; no observed leakage, rate limiting, or timeout |
| `darwin:package` this session | **Verified (2026-12-11)** | Clean tree `6ba8217`; see §14 SHAs |
| AppImage native build | **Not executed** | Scripts updated only |
| MSIX native build | **Not executed** / **Unsupported** on macOS host | Scripts updated only |

### OI-RC.1 corrective validation

On macOS Darwin 25.6, unrestricted host execution:

- `go test -count=1 ./...` — **Verified**.
- Relevant MCP/incident/resources/certhealth/argocd/gitops/git/helper race suites — **Verified**.
- D1–D10 targeted regressions and latest MCP rerun — **Verified**.
- `npm test` (5/5), `npm run build`, and Wails binding generation — **Verified**.
- Windows helper cross-build — **Verified compile-only**, not native runtime.
- `git diff --check` — **Verified**.

Packaged stdio, the running desktop bridge, loopback HTTP, public HTTPS, and a fresh Grok connector session were **not executed** in OI-RC.1. See [`mcp-live-integration-defects.md`](./mcp-live-integration-defects.md).

### OI-RC.2 correctness validation

On macOS Darwin 25.6, unrestricted host execution:

| Check | Classification |
|---|---|
| `go test -count=1 ./...` (32 packages) | **Verified** |
| `go test -race -count=1` on mcp/*, incident, resources, certhealth, argocd, gitops, git, helper | **Verified** |
| N1 `expectedUid` (match, mismatch, recreated, omitted, mid-request replacement; JSON-RPC code) | **Verified (automated)** |
| N2 HTTP 401 for missing/malformed/unknown/expired/revoked bearer, 200 valid, `no-store` on all | **Verified (automated, real store and handler)** |
| N3 build provenance sanitized; built helper shows `vcs.revision` = `HEAD`, `vcs.modified=true` | **Verified (automated + local binary)** |
| N4 drift availability/coverage/freshness separation; cache-only never lazy-fetches | **Verified (automated)** |
| D5–D9 regressions | **Verified (automated)** |
| `npm test` 5/5, `npm run build`, `wails3 generate bindings -ts -i` | **Verified** |
| Helper isolation; Windows and Linux helper cross-builds | **Verified (compile-only)** |
| `git diff --check` | **Verified** |
| Real cached Git comparison | **Not executed** (operator fixture prepared) |
| Grok connector, packaged stdio, loopback HTTP, AppImage, MSIX | **Not executed** |

### OI-RC.3 contract consistency and build provenance

`HEAD` `93b6063082cbf5e7a7a73eacfc3d75d797182b88`, working tree modified (uncommitted). Details are in [`mcp-live-integration-defects.md`](./mcp-live-integration-defects.md).

| Check | Classification |
|---|---|
| `go test -count=1 ./...` (32 packages), race on MCP/incident/resources/certhealth/argocd/gitops/git/cmd | **Verified** |
| N3 Taskfile build-metadata fallback; `revisionSource`; no fabricated `0.1.0` version | **Verified (automated + dry-run + /tmp production build)** |
| Running Desktop process (PID 4948, then 18912 with an identical sha256) build inputs: `-X main.buildRevision=<HEAD> -X main.buildModified=true` | **Verified (`ps`, `lsof`, `go version -m`)**; live `get_grant_capabilities` response **Not observed** |
| N5 Pending Pod capacity coverage (available / withheld / not_applicable / partial / unavailable / not_collected) | **Verified (automated)** |
| N6 `not_found` before ownership/compare; distinct `upstream_forbidden`, `timeout`, `canceled` | **Verified (automated)** |
| N7 `mode` rejected by schema; implicit modes documented | **Verified (automated)**; expected behavior |
| Subject UID: omitted = empty, exported on drift `cache_miss`, mid-request replacement | **Verified (automated)** |
| Summary `budget` scope (`per_namespace` / `cluster_wide`) | **Verified (automated)** |
| D8 Normal vs Warning BackOff end to end | **Verified (automated)**; expected behavior |
| Contract matrix: 13 tools × revoked / replaced epoch; local vs HTTP parity | **Verified (automated)** |
| `npm test` 5/5, `npm run build`, bindings, helper isolation and cross-builds, `git diff --check` | **Verified** |
| Clean-commit RC build (`modified: false`) | **Not executed** (requires committing; not authorized) |

## 9. Packaging changes in this RC

- `build/linux/appimage/build.sh` — copies `HELPER_BINARY` to `AppDir/usr/bin/biebie-kube-mcp`.
- `build/linux/Taskfile.yml` `create:appimage` — requires helper, stages via `build.sh`.
- `build/windows/Taskfile.yml` `create:msix:package` — stages `biebie-kube-mcp.exe` beside the desktop EXE before `wails3 tool msix`.

Native confirmation that the resulting AppImage/MSIX contains and can invoke the helper remains a **release blocker**.

## 10. External operator gates

### Live MCP checklist (disposable grant, non-prod cluster)

For each transport (stdio / loopback HTTP / public HTTPS):

1. Initialize MCP session.
2. `tools/list` → exactly 13 tools.
3. `get_grant_capabilities` → matches grant; no cluster fan-out.
4. Authorized `list_resources` / `get_resource_summary`.
5. Denied kind / namespace → `forbidden_scope` / `withheld_by_grant`; zero unauthorized kube calls (where observable).
6. Rotate credential → old bearer fails; new succeeds.
7. Revoke → both transports fail; `Cache-Control: no-store` on HTTP 401.
8. Expire grant → rejected.
9. Disconnect / replace session epoch → stale epoch.
10. Desktop shutdown → `desktop_unavailable`.
11. Confirm no bearer/plaintext secrets in Activity or logs.

### Grok smoke matrix (record one of)

| Tool | Successfully called | Correctly denied | Correctly unavailable | Not supported by cluster | Not executed |
|---|---|---|---|---|---|
| `get_grant_capabilities` | | | | | |
| `list_shared_clusters` | | | | | |
| `list_resources` | | | | | |
| `get_resource_summary` | | | | | |
| `explain_resource` | | | | | |
| `get_related_resources` | | | | | |
| `get_resource_events` | | | | | |
| `get_resource_metrics` | | | | | |
| `get_cluster_summary` | | | | | |
| `get_node_capacity` | | | | | |
| `get_certificate_health` | | | | | |
| `get_gitops_status` | | | | | |
| `get_gitops_drift` | | | | | |

Do not claim Grok validation from SDK or curl alone.

## 11. Release blockers

Each external gate is separate; none is implied by another.

1. Actual Grok connector retest: fresh session, 13 tools, both GitOps tools, record `build.revision` and `build.modified` (**Pending external operator**).
2. Packaged stdio helper with a disposable grant (**Not executed**).
3. Loopback HTTP from a packaged app (**Not executed**).
4. Native Linux AppImage install verifying helper path discovery (**Not executed**).
5. Native Windows MSIX install verifying helper beside EXE (**Not executed**).
6. Real cached Git comparison on a disposable fixture (**Not executed**); `cache_miss` alone does not count.
7. Revoke or rotate every remote bearer ever passed literally in process arguments (**Operator action; not verifiable from the repository**).
8. RC build from a clean committed tree with `modified: false` (**Verified** §14). Live `get_grant_capabilities` JSON with matching revision (**Not executed** — no disposable grant on host).
9. Live expired and revoked bearer checks on the published endpoint (**Not executed**; automated tests pass).
10. Exhaustive redaction matrix on real cluster data (**Not executed**).

## 12. Final acceptance (live HTTPS test 4)

| Item | Result |
|---|---|
| 13 tools callable | **Live-verified** (direct HTTPS) |
| N8 Pod metrics label | **Live-verified** |
| N9 `collectionComplete` | **Live-verified** |
| N1 / N5 / N6 | **No regression observed** |
| Evidence vs invocation | **Documented** — successful call ≠ all sources `available` |
| GitOps `cache_miss` | **Expected** — unavailable, not drift success |
| Feature freeze | **Active** — no OI-RC.4 / OI-07 unless new release-blocking defect |

Production **NO-GO**. Development / observe-only pilot **GO WITH CONDITIONS**.

## 13. Accepted git baseline (Option A — no history rewrite)

Operator accepted **Option A:** MCP implementation and documentation land on `master` as:

| Commit | Role |
|---|---|
| `009c33f` | MCP Phase 1 (stdio, grants, bridge) |
| `93b6063` | Remote transport + Agent Access UI |
| `aa8cca2` | **MCP operational intelligence freeze** — 13 tools, 20 kinds, tests, docs |
| `6ba8217` | Chore only — remove unused `.tmp-iconwork` stub (RC build parent) |

No squashed `feat`/`docs` split was performed. **Do not commit:** `bin/`, `frontend/dist/`, `*.app`, `.token`, local MCP data. `updater-key.pem` remains a **public** verification key (tracked by design).

## 14. Clean RC build procedure (operator)

From a **clean** `git status --porcelain` after approved commits:

```bash
cd biebie-kube
git diff --check
git status --porcelain    # must be empty
git rev-parse HEAD          # record FULL_SHA

go test -count=1 ./internal/mcp/... ./cmd/biebie-kube-mcp/...
cd frontend && npm test && npm run build && cd ..

# macOS production package (example)
wails3 generate bindings -ts -i
wails3 task darwin:package APP_VERSION=0.2.24

DESKTOP=bin/biebie-kube.app/Contents/MacOS/biebie-kube
shasum -a 256 "$DESKTOP"
go version -m "$DESKTOP" | rg 'buildRevision|buildModified'

# Launch packaged app; disposable grant; get_grant_capabilities must show:
#   registeredToolCount: 13
#   build.revision: FULL_SHA (40-char)
#   build.modified: false
#   build.revisionSource: build_metadata or go_buildinfo
#   channel: release (production data dir)
```

Record Desktop SHA-256 and capabilities JSON in this file after execution. **Do not** use a dirty-tree dev binary as release proof.

### §14 execution record (2026-12-11)

| Field | Value |
|---|---|
| Host | macOS Darwin 25.6, arm64 |
| RC build commit | `6ba8217bec12249153dbdd704fae650343d6ce75` (clean `git status --porcelain`) |
| MCP implementation baseline | `aa8cca2edfd29316a10d03b4ed0abf696ff30bb5` |
| `APP_VERSION` | `0.2.24` |
| Taskfile stamp | `buildRevision=6ba8217…`, `buildModified=false` (embedded in Desktop binary strings) |
| Desktop SHA-256 | `77c7e51c49f4b53172df695dca1081503778c978bed5603000b769a65816f9a4` |
| Helper SHA-256 | `6b3ee124cec4b0ba2fb63515c30b051aa2058e7ed24c28c8155ff094fd0f3741` |
| Helper data dir (packaged) | `~/Library/Application Support/biebie-kube/mcp` |
| Pre-test suite | `go test ./...`, MCP race, `npm test`, `npm run build` — **pass** |
| `TestOIRCThirteenToolsRegistered` | **pass** |
| Packaged stdio MCP round-trip | **Not executed** — no local `mcp_*.token`; helper exits before serving |
| Packaged loopback HTTP | **Not executed** — default settings; no listener on `17890` |
| Live `get_grant_capabilities` | **Not executed** — requires disposable grant issued in UI |
| Serving artifact under test | Packaged `bin/biebie-kube.app` (process path verified while app was running) |

### Dependency provenance (`biebie-protocol`)

| Item | Value |
|---|---|
| Module | `github.com/ncmink/biebie-protocol v0.0.0` |
| `replace` | `../biebie-protocol` (monorepo side-by-side; intentional per `go.mod` comment) |
| Resolved sibling commit at RC | `2f9ca31c4f36a07f1ad2fa39106b10ebdd1eb061` (clean sibling tree) |
| Release implication | macOS package links the **local replace**, not a published module version — same as dev builds in this workspace layout |

## 15. Related documents

- [mcp-operational-intelligence-design.md](./mcp-operational-intelligence-design.md)
- [mcp-operational-intelligence-plan.md](./mcp-operational-intelligence-plan.md)
- [mcp-operational-intelligence-progress.md](./mcp-operational-intelligence-progress.md)
- [mcp-phase2-progress.md](./mcp-phase2-progress.md)
- [mcp-setup.md](./mcp-setup.md)
- [mcp-smoke-validation.md](./mcp-smoke-validation.md)
- [mcp-live-integration-defects.md](./mcp-live-integration-defects.md)

---

*Implementation complete does not mean production ready. Release only with demonstrated evidence.*
