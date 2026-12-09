# Certificate Health & Rotation Monitoring — Technical Design

**Status:** MVP implemented (API collectors, import, UI, incident rules) · **Scope:** Biebie Kube desktop

Implementation follows the same boundaries as [incident-workspace-spec-updated.md](incident-workspace-spec-updated.md): Vue → Wails services → Go domain/services → client-go; logic stays in Go.

## ไทย (สรุป)

ออกแบบ **Certificate Health** ให้ Biebie Kube ตรวจจับใบรับรองหมดอายุและการหมุน kubelet certificate ล้มเหลว **ก่อน** node NotReady กลายเป็น incident โดยรวบรวมข้อมูลแบบ read-only ผ่าน Kubernetes API (CSR, RBAC autoapprove, kubelet config, CA สาธารณะ, API server cert จาก TLS handshake) และให้ผู้ปฏิบัติการรันคำสั่งบน host เองแล้ว **paste/import** output (`kubeadm certs check-expiration`, `openssl x509` สำหรับ kubelet **client** cert) — แอปไม่ SSH, ไม่ exec บน host, ไม่ใช้ privileged DaemonSet, ไม่เก็บ private key, ไม่ approve CSR หรือ restart kubelet ข้อมูลที่ยังไม่ยืนยันแสดงเป็น **Unknown** ไม่ใช่ Healthy และเชื่อมกับ Explain Why ผ่านกฎ incident แบบมีหลักฐาน

## English (summary)

Certificate Health is a read-only feature: API collectors plus operator-run import for node-local PEM expiry. The app never SSHes, never host-execs, never deploys privileged collectors, never stores private keys, and never approves CSRs or restarts kubelet. Unverified data is **Unknown**, not Healthy. Findings integrate with the existing incident engine using evidence-backed rules.

---

## 1. Product goal and non-goals

### Goal

Identify certificate expiration and kubelet certificate rotation failures **before** they cause production outages (NotReady nodes, kubelet auth failures, stuck pending CSRs), with investigation guidance—not merely a table of dates.

Real-world reference: Kubernetes certificate incident and recovery patterns (expired kubelet client cert, pending CSRs, missing `kubeadm:node-autoapprove-certificate-rotation`, node NotReady with x509 errors).

### In scope (MVP)

- Unified **Certificate Health** view per cluster (certificates, CSR rotation health, kubeadm binding checks where applicable).
- Configurable warning thresholds: Healthy >30 days, Warning 8–30, Critical 0–7, Expired, Unknown.
- Correlation with node NotReady, kubelet auth signals, pending CSRs, rotation RBAC.
- Explain Why / incident rules for nodes (and cluster-level summary).
- Operator import path for control-plane kubeadm output and per-node kubelet client cert inspection.

### Non-goals (MVP)

- Auto-renew, auto-approve CSRs, RBAC changes, kubelet restart.
- Privileged DaemonSets or default SSH from Biebie Kube to nodes.
- Collecting or displaying private keys or CA private material.
- Legal-for-trade or PKI lifecycle management outside Kubernetes.
- Non-kubeadm distro-specific adapters (k3s, RKE2, EKS/GKE control-plane cert tooling)—API-only signals still apply; kubeadm-specific checks are skipped with clear messaging.
- Historical trends, alerting integrations, persistent audit log (may follow later).

---

## 2. Repository baseline (reuse)

| Area | Location | Reuse |
| --- | --- | --- |
| Incident engine | `internal/incident` | `EvidenceBundle`, `Analyze`, `domain.IncidentReport`, coverage/issues |
| Node evidence | `incident.Service.collectNode`, `resources.NodeDetail/NodeEvents` | Conditions, events, stuck pods |
| Node rules | `internal/incident/rules.go` | `node.not_ready`, event patterns |
| Cluster session | `internal/cluster.Manager` | `Client`, `SessionEpoch`, read-only sessions |
| TLS / API | `internal/kube/factory.go` | `ServerName` preserved on tunnel; no TLS skip |
| Policy | `internal/policy` | No new capability (read-only inspection) |
| UI pattern | `IncidentPanel.vue`, `Cluster.vue` tabs | Panel + cluster child route |
| Wails | `core.go`, `service_*.go` | New `CertHealthService` + `internal/certhealth` |

**Confirmed gaps:** No `certificates.k8s.io` client usage, no CSR/RBAC inspection, no host-level collection. Terminal exec is **pod-only** (`internal/terminal`).

---

## 3. Architecture

```mermaid
flowchart TB
    subgraph ui [Frontend]
        CertView[CertificateHealth.vue]
        ImportPanel[NodeDataImport.vue]
    end
    subgraph wails [Application layer]
        CertSvc[CertHealthService]
    end
    subgraph go [internal/certhealth]
        Collect[Collectors]
        Parse[parse.go]
        Eval[eval.go]
        Import[import.go]
    end
    subgraph k8s [Read-only sources]
        API[Kubernetes API]
        TLS[API server TLS peer chain]
    end
    subgraph inc [internal/incident]
        RulesCert[rules_cert.go]
    end
    CertView --> CertSvc
    ImportPanel --> CertSvc
    CertSvc --> Collect
    CertSvc --> Import
    Import --> Parse
    Collect --> API
    Collect --> TLS
    Parse --> Eval
    Collect --> Eval
    Eval --> CertReport[CertHealthReport]
    Eval --> RulesCert
    RulesCert --> IncidentReport[IncidentReport findings]
```

### Package layout (proposed)

```text
biebie-kube/
├── internal/
│   ├── domain/certhealth.go          # DTOs
│   └── certhealth/
│       ├── service.go                # Orchestration, session epoch
│       ├── api_collect.go            # CSR, RBAC, ConfigMap, nodes, leases
│       ├── api_certs_public.go       # kube-root-ca.crt, apiserver observed cert
│       ├── parse_kubeadm.go
│       ├── parse_openssl.go
│       ├── parse_kubelet_config.go
│       ├── import.go                 # Sanitize paste, bind to node
│       ├── eval.go                   # Thresholds, rollup, CSR rotation status
│       ├── eval_test.go
│       ├── parse_*_test.go
│       └── api_collect_test.go       # fake clientset
├── internal/incident/
│   └── rules_cert.go                 # Certificate findings
├── service_certhealth.go
└── frontend/src/
    ├── views/CertificateHealth.vue
    └── components/certhealth/...
```

**Boundary:** All parsing, threshold logic, and rule evaluation live in Go. Vue renders DTOs only.

### Incident integration

- `incident.Service` accepts an optional `certhealth.SnapshotProvider` (interface) for the active cluster session.
- `collectNode` appends certificate evidence references (expiry status, CSR state for that node, import freshness) to `EvidenceBundle`.
- `Analyze` calls `certRules(bundle)` after existing node rules.
- Cluster Certificate Health view calls the same evaluator + emits a synthetic `IncidentReport` with cluster-scoped findings (no single `ResourceRef` root), or embeds `findings[]` inside `CertHealthReport`—**proposed:** embed in `CertHealthReport` and reuse finding shape from `domain.IncidentFinding` for UI parity.

---

## 4. Data model (`internal/domain/certhealth.go`)

### Enumerations

```go
// CertStatus — zero value MUST be unknown (never healthy by default).
type CertStatus string
const (
    CertStatusUnknown  CertStatus = "unknown"
    CertStatusHealthy  CertStatus = "healthy"
    CertStatusWarning  CertStatus = "warning"
    CertStatusCritical CertStatus = "critical"
    CertStatusExpired  CertStatus = "expired"
)

type CertType string
const (
    CertTypeKubeadmControlPlane     CertType = "kubeadm_control_plane"
    CertTypeKubeadmCA               CertType = "kubeadm_ca"
    CertTypeKubeletClient           CertType = "kubelet_client"   // NOT serving
    CertTypeKubeletServing          CertType = "kubelet_serving"  // separate type always
    CertTypeAPIServerServingObserved CertType = "apiserver_serving_observed"
    CertTypeClusterCAPublic         CertType = "cluster_ca_public"
)

type CertSource string
const (
    CertSourceAPI       CertSource = "api"
    CertSourceImported  CertSource = "imported"
    CertSourceObserved  CertSource = "observed" // TLS handshake
)

type NodeAccessState string
const (
    NodeAccessNotConfigured NodeAccessState = "not_configured"
    NodeAccessImported      NodeAccessState = "imported"
    NodeAccessStaleImport   NodeAccessState = "stale_import"
    NodeAccessAPIOnly       NodeAccessState = "api_only"
)

type CSRRotationStatus string
const (
    CSRRotationOK           CSRRotationStatus = "ok"
    CSRRotationPending      CSRRotationStatus = "pending"
    CSRRotationDenied       CSRRotationStatus = "denied"
    CSRRotationFailed       CSRRotationStatus = "failed"
    CSRRotationNoRecentCSR  CSRRotationStatus = "no_recent_csr"
    CSRRotationUnknown      CSRRotationStatus = "unknown"
)
```

### Thresholds

```go
type CertThresholds struct {
    WarningDays  int // default 30 — healthy if days remaining > WarningDays
    CriticalDays int // default 7  — critical if 0 <= days <= CriticalDays
}
// Boundaries (inclusive/exclusive):
//   expired: NotAfter < now
//   critical: 0 <= days <= CriticalDays
//   warning: CriticalDays < days <= WarningDays
//   healthy: days > WarningDays
//   unknown: no NotAfter or stale import or collection failed
```

Per-cluster overrides stored in app settings (`internal/store` extension)—see §11 open decision.

### Core records

| Type | Fields (summary) |
| --- | --- |
| `CertRecord` | `ClusterID`, `Node` (empty for cluster-scoped), `NodeRole` (`control-plane` / `worker` / `unknown`), `Type`, `Name`, `Subject`, `Issuer`, `NotBefore`, `NotAfter`, `DaysRemaining *int`, `Status`, `ExternallyManaged *bool`, `Source`, `CollectedAt`, `FileHealth *CertFileHealth`, `Reason` (why unknown) |
| `CertFileHealth` | `PathPresent`, `SymlinkTarget`, `SymlinkResolves`, `PairedKeyPresent` — booleans/metadata only |
| `RotationConfig` | `RotateCertificates *bool`, `ServerTLSBootstrap *bool`, `Source` (`kubelet_config_cm` / `imported_file` / `unavailable`) |
| `CSRRecord` | `Name`, `SignerName`, `Requestor`, `Groups`, `State`, `CreatedAt`, `Age`, `Usages`, `NodeName`, `ConditionReason` — no PEM body stored |
| `RotationBinding` | `ClusterRole`, `ClusterRoleBinding`, `Subjects`, `Present`, `Misconfigured`, `Detail` |
| `NodeCertSummary` | `NodeName`, `Role`, `AccessState`, `KubeletClient *CertRecord`, `Rotation CSRRotationStatus`, `RotationConfig` |
| `CertHealthReport` | `ClusterID`, `SessionEpoch`, `CollectedAt`, `Thresholds`, `Records[]`, `CSRs[]`, `Bindings[]`, `Nodes[]`, `Findings[]` (`IncidentFinding`), `Coverage` (`IncidentCoverage`), `Issues[]` (`IncidentIssue`) |

### Status rollup

Cluster banner uses **worst** status with ordering:

`expired` > `critical` > `warning` > `unknown` > `healthy`

`unknown` ranks above `healthy` so missing node data cannot be masked by API-only healthy rows (e.g. CSR list OK but kubelet client expiry unknown).

---

## 5. Read-only collection strategy

### 5.A Kubernetes API (automatic)

Uses existing kubeconfig identity and `cluster.Manager.Client(clusterID)`. Each collector runs independently; failures become `IncidentIssue` + partial coverage.

| Collector | API / mechanism | Output |
| --- | --- | --- |
| **CSRs** | `certificates.k8s.io/v1` `CertificateSigningRequest` list | Classify pending / approved / denied / failed / issued; `spec.signerName`, `spec.usages`, requestor from `spec.username` + `spec.groups`, age from `creationTimestamp`, node from CN `system:node:<name>` |
| **Rotation RBAC** | Only if `kube-system/kubeadm-config` ConfigMap exists | Get CRBs `kubeadm:node-autoapprove-bootstrap`, `kubeadm:node-autoapprove-certificate-rotation`; CRs `system:certificates.k8s.io:certificatesigningrequests:nodeclient`, `...:selfnodeclient`; verify subjects include `system:nodes` group |
| **Kubelet rotation defaults** | `kube-system/kubelet-config` ConfigMap | Parse KubeletConfiguration YAML for `rotateCertificates`, `serverTLSBootstrap` only |
| **Nodes** | `core/v1` Node list | Ready condition, roles, kubelet version |
| **Leases** | `coordination.k8s.io/v1` Lease per node (name = node name) | `renewTime` for correlation (stale lease ≠ cert expiry but supports incident narrative) |
| **Cluster CA (public)** | `kube-system/kube-root-ca.crt` ConfigMap key `ca.crt` | Parse X.509 PEM, expiry only |
| **API server serving (observed)** | TLS connection to `rest.Config.Host` with verification **on** | Peer certificates from handshake; expiry of leaf serving cert; `ServerName` from config (tunnel-safe) |

**RBAC required (document in UI when forbidden):**

- `certificatesigningrequests` — `list`, `get`
- `clusterrolebindings`, `clusterroles` — `get` (for kubeadm binding check)
- `configmaps` in `kube-system` — `get`
- `nodes`, `leases` — `list`, `get`

**Signer names (kubelet rotation):**

- Client: `kubernetes.io/kube-apiserver-client-kubelet`
- Serving (tracked separately, often from CSR): `kubernetes.io/kubelet-serving`

Pending CSR age threshold: default **24h** (configurable)—see §11.

### 5.B Node-level (operator-run, import-only)

No network path from Biebie Kube to the node. The UI shows **copy-paste commands**; the operator runs them with their own sudo/SSH/session.

**Control plane (kubeadm)—one import per cluster or per host label:**

```bash
sudo kubeadm certs check-expiration
```

Copy full stdout. Parser extracts table rows: certificate name, `RESIDUAL TIME`, `EXPIRES`, `EXTERNALLY MANAGED`, `CERTIFICATE AUTHORITY`, and CA rows.

**Every node (kubelet client cert—not serving):**

kubeadm / standard kubelet:

```bash
sudo openssl x509 \
  -in /var/lib/kubelet/pki/kubelet-client-current.pem \
  -noout -dates -subject
```

RKE2 (kubelet managed by `rke2-server` / `rke2-agent`, not `kubelet.service`):

```bash
sudo openssl x509 \
  -in /var/lib/rancher/rke2/agent/client-kubelet.crt \
  -noout -dates -subject
```

Optional symlink health (paste output, kubeadm path):

```bash
ls -l /var/lib/kubelet/pki/kubelet-client-current.pem
```

Optional rotation flags on node (paste):

```bash
grep -E 'rotateCertificates|serverTLSBootstrap' /var/lib/kubelet/config.yaml
```

**Import workflow:**

1. User selects cluster node (or “control plane host” for kubeadm block).
2. User selects import kind: `kubeadm_expiration` | `kubelet_client_openssl` | `kubelet_config_snippet` | `kubelet_pki_ls`.
3. User pastes text or selects a local file (read in Go, never uploaded elsewhere).
4. `import.go` validates: max size (e.g. 256 KiB), reject `BEGIN PRIVATE KEY` / `BEGIN RSA PRIVATE KEY`, reject obvious secret markers.
5. Parser runs; for kubelet client, `subject` must match `CN=system:node:<selectedNodeName>` (or equivalent OID form).
6. Store **parsed fields only** in session memory; optional persistence of parsed structs + `CollectedAt` (§11).
7. If import age > `ImportFreshnessDays` (default 7), `NodeAccessState = stale_import` and kubelet client records forced to `unknown` with reason “last verified N days ago”.

**Distribution caveats (shown in UI):**

- `kubeadm` may be absent (k3s, RKE2, managed control planes)—use API + kubelet import only. On RKE2/k3s, kubelet client certs live at `/var/lib/rancher/{rke2,k3s}/agent/client-kubelet.crt`; `sudo rke2 certificate check` / `sudo k3s certificate check` on each node is imported as `rancher_component` / `rancher_ca` records (CAs de-duplicated by subject), and its `client-kubelet.crt` line also counts as that node's kubelet client check.

**Distribution detection (`distribution.go`):** the report infers the distribution from node `kubeletVersion` suffixes (`+rke2`, `+k3s`, `-eks-`, `-gke.`), then node labels (`kubernetes.azure.com/*` for AKS, which ships a plain version), then the `kubeadm-config` ConfigMap. The majority across nodes wins. `report.commands` lists only the commands for that distribution; EKS/GKE/AKS get only the kubelet command (`managedControlPlane = true`), and an undetected cluster gets every variant.
- Paths may differ on non-standard installs; import errors explain mismatch without guessing.

**Kubelet serving vs client:**

- Default import type is **client** (`kubelet-client-current.pem`).
- Serving certs use separate import type and path hints (`kubelet-server-current.pem` / `kubelet.crt`); parser checks subject/EKU when present; user cannot label client output as serving.

---

## 6. Evaluator (`eval.go`)

Pure functions, table-tested.

- `EvaluateCert(notAfter, now, thresholds) → CertStatus, daysRemaining`
- `EvaluateRecord(rec, importFreshness) → CertRecord` (may downgrade to unknown)
- `RotationStatusForNode(node, csrs, clientCert, rotationConfig, pendingAge) → CSRRotationStatus`
- `RollupStatus(records []CertRecord) → CertStatus`
- `RotationExpectedButMissing`: client cert in warning/critical window, `rotateCertificates=true`, no approved client CSR in last N days → flag in node summary (feeds incident rule)

---

## 7. Incident intelligence (`internal/incident/rules_cert.go`)

Rules follow `domain.IncidentFinding` conventions. **Confirmed** only with direct cert expiry or explicit API/event text; otherwise **supported** or informational.

| Rule ID | Trigger (summary) | Severity |
| --- | --- | --- |
| `cert.kubelet_client_expired_node_not_ready` | Imported client cert expired + Ready False/Unknown | critical |
| `cert.kubelet_auth_error` | Node warning events / Ready message: Unauthorized, x509 expired, failed to rotate | critical / warning |
| `cert.csr_pending` | Pending kubelet client CSR age > threshold | warning |
| `cert.rotation_approval_missing` | kubeadm cluster + missing/misconfigured autoapprove rotation binding + pending CSRs | critical |
| `cert.rotation_failed` | Denied/failed CSR for node, or critical window + rotation on + no approval | critical |
| `cert.expired` | Any record status expired | critical |
| `cert.expiring_soon` | Warning or critical threshold | warning / critical |
| `cert.node_data_unavailable` | No import / stale import for worker needing client cert check | informational |

**Next steps** are investigative only, e.g.:

- Run the shown `openssl` / `kubeadm` commands on the correct host.
- Review pending CSRs and verify requestor identity before any manual approval (outside Biebie Kube).
- Inspect kubelet logs on the node for rotation errors.
- Confirm `kubeadm:node-autoapprove-certificate-rotation` exists and references `system:nodes`.

**Fixture:** Golden test reproducing expired kubelet client + NotReady + pending CSR + missing binding → expected rule IDs and confidence classes.

---

## 8. UI structure

### Route

- `/cluster/:clusterId/certificates` — child of `Cluster.vue`, new tab **Certificates** (or **Cert health**).

### View: `CertificateHealth.vue`

- Coverage banner (`complete` / `partial` / `unknown`) with counts: “Node-level data not provided for M of N nodes”.
- Worst-status summary chip for cluster.
- Threshold display (read from settings) with legend: Healthy / Warning / Critical / Expired / Unknown.
- Actions: **Refresh** (re-run API collectors), **Import node data** (opens panel). No Approve/Deny/Renew/Restart.

### Components (`frontend/src/components/certhealth/`)

| Component | Responsibility |
| --- | --- |
| `CertHealthTable.vue` | Unified table: Cluster, Node, Role, Type, Expiration, Days remaining, Status, CSR rotation |
| `CertStatusBadge.vue` | Color mapping; **Unknown** neutral/amber, never green |
| `CSRTable.vue` | Pending/approved/denied with signer, requestor, age |
| `RotationBindingsCard.vue` | kubeadm autoapprove bindings state |
| `NodeDataImport.vue` | Commands, paste area, file picker, validation errors |
| `CertFindingsList.vue` | Renders `IncidentFinding` list (shared styles with Explain) |

### Node detail / Explain Why

- On `ResourceDetail` for `nodes`, Explain panel includes certificate findings when provider is wired.

### Settings

- Default thresholds (30 / 7 days), pending CSR age, import freshness days—location §11.

---

## 9. Wails API (proposed)

```go
// service_certhealth.go
func (s *CertHealthService) GetReport(ctx context.Context, clusterID string) (domain.CertHealthReport, error)
func (s *CertHealthService) Refresh(ctx context.Context, clusterID string) (domain.CertHealthReport, error)
func (s *CertHealthService) ImportNodeData(ctx context.Context, clusterID string, req domain.CertImportRequest) (domain.CertImportResult, error)
func (s *CertHealthService) ClearNodeImport(ctx context.Context, clusterID string, nodeName string) error
```

`CertImportRequest`: `NodeName`, `Kind` (import type), `Text` (paste). `CertImportResult`: parsed record count, issues, updated `NodeAccessState`.

All methods check `SessionEpoch` before returning cached imports.

---

## 10. Error handling

| Situation | Behavior |
| --- | --- |
| CSR list forbidden | Issue `scope=csr code=forbidden`; CSR table empty; rotation status unknown |
| Partial collectors fail | `Coverage.state=partial`, `Missing[]` lists scopes |
| Parse error | Import rejected; message names line/field; no partial trust |
| Session reconnect | Epoch mismatch discards in-flight UI merge |
| kubeadm not applicable | Bindings card hidden or “Not a kubeadm cluster (no kubeadm-config)” |
| No node import | Kubelet client rows absent or explicit placeholder row with Unknown |

Errors crossing to UI use `describe(err)` pattern; no raw kubeconfig paths beyond existing home trimming.

---

## 11. Security boundaries

| Requirement | Design |
| --- | --- |
| Read-only | Only `get`/`list`/`watch` on API; no CSR approve/deny/create |
| No privileged DaemonSet | Default collection is API + import only |
| No private keys | Import rejects key PEM; collectors never read `/etc/kubernetes/pki/*.key` |
| No CA private keys | Only `ca.crt` public material |
| No auto-remediation | No kubelet restart, no cert renewal |
| Node access | Explicit operator authorization outside the app |
| AI context | Only parsed expiry/status fields—no paste buffer |
| Policy | No new `domain.Capability`; cert health always allowed in read-only mode |

**Tests (implementation phase):**

- `certhealth` package static check: no `Create`/`Update`/`Delete`/`Approve` on CSR clients.
- Fake clientset action recorder asserts verbs.
- Import golden files must not contain private keys.

---

## 12. Tests and acceptance criteria

### Unit tests

- Threshold boundaries: 31, 30, 8, 7, 0, -1 days; expired at `NotAfter` in the past.
- `parse_kubeadm`: externally managed column, CA rows, varied column spacing.
- `parse_openssl`: dates + subject; mismatch node name → error.
- Import sanitizer: reject private key block.
- Serving vs client separation.

### Integration tests (fake clientset)

- CSR states and signer filtering.
- Bindings present / missing / wrong subject.
- Non-kubeadm: no `kubeadm-config` → skip binding collector without failure.
- Forbidden CSR list → issue + unknown rotation.

### Incident fixtures

- Full scenario: expired client import + NotReady + pending CSR + missing rotation binding → `cert.kubelet_client_expired_node_not_ready`, `cert.rotation_approval_missing`, `cert.csr_pending`.
- API-only partial evidence → downgraded confidence + `cert.node_data_unavailable`.

### Acceptance (manual / e2e checklist)

1. Cluster with pending kubelet CSRs shows them with age and signer.
2. kubeadm cluster missing rotation CRB shows critical finding with next steps.
3. Without import, kubelet client expiry shows **Unknown** and displays exact openssl command.
4. With expired imported client cert and NotReady node, status **Expired** and critical finding with evidence IDs.
5. Refresh and import do not change cluster state (no writes).
6. Unknown badge never uses healthy styling.

---

## 13. MVP implementation slices

| Slice | Deliverable |
| --- | --- |
| **1 — API core** | CSR collector, bindings (kubeadm), kubelet-config CM, public CA + apiserver observed cert, evaluator, `GetReport`/`Refresh`, basic table UI |
| **2 — Import** | kubeadm/openssl parsers, import UI, stale import handling, node access state |
| **3 — Incident** | `rules_cert.go`, node Explain integration, cluster findings list, golden fixtures |
| **4 — Polish** | Settings thresholds, coverage banner, docs link from Overview |

**Deferred:** SSH automation, debug pod collectors, distro adapters, persistence/history, notifications.

---

## 14. Design review — open decisions

Decisions to confirm **before** implementation:

| # | Topic | Options | Recommendation |
| --- | --- | --- | --- |
| 1 | **Import persistence** | Session-only vs persist parsed `CertRecord` in `internal/store` per cluster+node | Session-only for MVP; optional persist in slice 4 if users need multi-day dashboard without re-import |
| 2 | **Threshold storage** | Global settings vs per-cluster in store | Per-cluster override in store with global defaults (matches cluster access mode pattern) |
| 3 | **Pending CSR age** | Fixed 24h vs configurable | Configurable default 24h in settings |
| 4 | **kubeadm import scope** | One import for whole cluster vs per control-plane node | Single paste attaches control-plane certs to cluster-level rows; optional node label field for multi-CP |
| 5 | **Explain cluster findings** | Embed in `CertHealthReport` only vs also callable `ExplainClusterCertificates` | Embed in report for MVP; reuse finding DTO |
| 6 | **Non-kubeadm messaging** | Hide bindings card vs show “skipped” | Show skipped state with reason (transparency) |
| 7 | **API server cert** | Observed TLS only vs also try `extension-apiserver-authentication` | Observed TLS only for MVP (no extra RBAC) |

**Approval gate:** No changes to `internal/certhealth`, services, or Vue until this document is reviewed and open decisions are accepted (or amended in a follow-up doc revision).

---

## 15. Multi-provider model (implemented, supersedes parts of §4–§9)

**ไทย:** รายงานแยกเป็น 4 มิติ (Expiry, Rotation, Coverage, Freshness) และรวมเป็น Overall ตามลำดับ expired > critical > warning > incomplete > unknown > healthy — node ที่ยังไม่ได้ตรวจจะไม่มีวันเป็น Healthy, ข้อมูลเก่าไม่นับเป็น coverage, และการที่ไม่มี CSR ค้างไม่ได้แปลว่า rotation สำเร็จ ทุก provider ใช้ชุด check เดียวกัน ส่วนที่ไม่เกี่ยวข้องแสดงเป็น N/A หรือ provider-managed

**English:**

- **Dimensions.** `expiry` (current, checked records only), `rotation` (positive evidence only), `coverage` (nodes with fresh kubelet client data, plus control-plane certs on self-managed control planes), `freshness` (stale data is reported and never counts). `Overall` = first of expired > critical > warning > incomplete > unknown, else healthy.
- **Provider.** Detected from kubelet versions, node labels and `kubeadm-config`; the operator can override it per cluster (persisted in the store with an optional Prometheus reference). EKS/AKS/GKE control-plane certificates are `provider_managed`, never healthy. RKE2/k3s renewal window is 120 days from 1.26.13 / 1.27.10 / 1.28.6 / 1.29.1 and later minors, otherwise 90; the oldest node decides.
- **Checks (same list for every provider).** `api-endpoint-tls`, `apiserver-serving`, `control-plane-certs`, `ca-bundles`, `kubelet-config`, `csr-approval-rbac`, `csr-rotation`, `rke2-expiration-events`, `kubelet-metrics`. `kubelet-config` missing on non-kubeadm clusters is `not_applicable`.
- **Rotation.** kubeadm/cloud: `ok` only from an issued kubelet-client CSR younger than the csrcleaner TTL (1h) or Prometheus with zero renew errors and a finite TTL; denied → failing, pending > 24h or `rotateCertificates: false` → stalled; otherwise unknown. RKE2/k3s: CSR rotation is N/A; `due` inside the renewal window (advisory: restart the service on that node — Biebie Kube does not), `not_due` outside it.
- **TLS.** Handshake verified against kubeconfig `certificate-authority-data`, then `certificate-authority` file, then system roots, with hostname check. Failures are classified (`unknown_authority`, `hostname_mismatch`, `expired`, `unreachable`) with the presented subject/issuer and next steps; the record stays unverified and never healthy. The endpoint is the API server only if the leaf chains to `kube-root-ca.crt` or carries `kubernetes.default` SANs; a URL path or another CA means a load balancer/proxy.
- **Sources.** API (nodes, CSRs, `CertificateExpirationWarning` events on nodes, `kube-root-ca.crt`, `extension-apiserver-authentication` CA bundles, kubeadm RBAC), Prometheus via `services/proxy` (`kubelet_certificate_manager_client_ttl_seconds`, `increase(…expiration_renew_errors[24h])`; `+Inf`/NaN/missing = unknown), and paste (`rke2|k3s certificate check` log or `--output table`, `kubeadm certs check-expiration`, `openssl x509 -dates -subject [-issuer]`). Events older than 24h and pastes older than 7 days are stale.
- **Import.** Rows for one file are a leaf plus its CA chain, not copies. Output without a hostname (kubeadm, non-kubelet openssl, config snippets) returns `nodeRequired` until a node is chosen; a shell prompt host is accepted only if it is a cluster node. Names are resolved to the real node name, and nodes carry a `displayName` (shortest unique) so each node is shown once.
- **Boundaries.** Only `get`/`list` on the API plus `get services/proxy` on the configured Prometheus service; no SSH, DaemonSet, `nodes/proxy`, CSR approval, renewal or rotation. Covered by `TestAcceptanceReadOnly`.

## 16. MCP exposure (`get_certificate_health`, OI-05)

**ไทย:** MCP ไม่เปิด `CertHealthReport` ดิบ — ใช้ engine เดียวกับ Desktop แล้วฉายผ่าน `export.CertHealthFromReport` โดยต้องมี `cert.health.read` + `cluster_scoped_inventory` + tool ใน grant; `cert.health` แบบ evidence-only ใช้ Explain อย่างเดียว ไม่เรียก tool นี้; ชื่อ node / ตัวกรอง `nodeName` ต้องมี `nodes.nodes` ก่อน

**English:** The MCP tool calls the same read-only collector as the UI (`certhealth.Service.Report`) and exports only allowlisted fields. Permission **`cert.health.read`** is separate from evidence-only **`cert.health`**; node names and `nodeName` filtering require **`nodes.nodes`**. Collection boundaries in §15 (no SSH, no CSR mutation, no imports triggered by MCP) are unchanged.

## 17. References

- Product direction: [product-strategy.md](product-strategy.md) (read-only by default)
- Incident patterns: [incident-workspace-spec-updated.md](incident-workspace-spec-updated.md)
- Kubernetes CSR API: `certificates.k8s.io/v1`
- kubeadm auto-approve: ClusterRoleBindings `kubeadm:node-autoapprove-certificate-rotation`, `kubeadm:node-autoapprove-bootstrap`
- Kubelet client cert paths: kubeadm `/var/lib/kubelet/pki/kubelet-client-current.pem`; RKE2 `/var/lib/rancher/rke2/agent/client-kubelet.crt` (client, not serving)
