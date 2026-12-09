import {
  McpCapability,
  McpClientPreset,
  McpResourcePermissionID,
  McpTool,
  type McpActivityEntry,
  type McpGrant,
  type McpPermissionDefinition,
  type McpPermissionGroup,
  type McpRemotePublication,
} from '@bindings/biebie-kube/internal/domain'
import type { Cluster } from '@/types'

export type AgentIconKind = 'cursor' | 'claude' | 'codex' | 'gemini' | 'grok' | 'custom'

export type AgentConnectionKind = 'local' | 'remote' | 'dual' | 'none'

export type AgentAuthStatus = 'authorized' | 'expiring' | 'expired' | 'unresolved' | 'no_credentials'

export interface AgentPresetOption {
  id: McpClientPreset
  title: string
  defaultLabel: string
  icon: AgentIconKind
  defaultTransport: 'local' | 'remote'
  hint: string
}

export const AGENT_PRESETS: AgentPresetOption[] = [
  {
    id: McpClientPreset.McpClientCursor,
    title: 'Cursor',
    defaultLabel: 'Cursor',
    icon: 'cursor',
    defaultTransport: 'local',
    hint: 'Desktop IDE via local stdio helper',
  },
  {
    id: McpClientPreset.McpClientClaudeCode,
    title: 'Claude Code',
    defaultLabel: 'Claude Code',
    icon: 'claude',
    defaultTransport: 'local',
    hint: 'CLI agent via local stdio helper',
  },
  {
    id: McpClientPreset.McpClientCodex,
    title: 'Codex',
    defaultLabel: 'Codex',
    icon: 'codex',
    defaultTransport: 'local',
    hint: 'Local or remote MCP client',
  },
  {
    id: McpClientPreset.McpClientGemini,
    title: 'Gemini CLI',
    defaultLabel: 'Gemini CLI',
    icon: 'gemini',
    defaultTransport: 'local',
    hint: 'CLI agent via local stdio helper',
  },
  {
    id: McpClientPreset.McpClientGrok,
    title: 'Grok',
    defaultLabel: 'Grok',
    icon: 'grok',
    defaultTransport: 'remote',
    hint: 'Remote Streamable HTTP connector',
  },
  {
    id: McpClientPreset.McpClientCustom,
    title: 'Custom agent',
    defaultLabel: 'Custom agent',
    icon: 'custom',
    defaultTransport: 'local',
    hint: 'Any MCP-compatible local or remote client',
  },
]

export interface PermissionPreset {
  id: string
  label: string
  description: string
  permissions: McpResourcePermissionID[]
  requiresClusterScoped: boolean
}

export const PERMISSION_PRESETS: PermissionPreset[] = [
  {
    id: 'minimal-pods',
    label: 'Pods & Deployments',
    description: 'Inspect pod health and deployment rollouts in selected namespaces.',
    permissions: [McpResourcePermissionID.PermPods, McpResourcePermissionID.PermDeploy],
    requiresClusterScoped: false,
  },
  {
    id: 'namespace-triage',
    label: 'Namespace Triage',
    description: 'All implemented workload types, Services, and PersistentVolumeClaims.',
    permissions: [
      McpResourcePermissionID.PermPods,
      McpResourcePermissionID.PermDeploy,
      McpResourcePermissionID.PermSTS,
      McpResourcePermissionID.PermDS,
      McpResourcePermissionID.PermRS,
      McpResourcePermissionID.PermJobs,
      McpResourcePermissionID.PermCronJobs,
      McpResourcePermissionID.PermSvc,
      McpResourcePermissionID.PermPVC,
    ],
    requiresClusterScoped: false,
  },
  {
    id: 'full-read',
    label: 'Namespace + Cluster Nodes',
    description: 'Includes namespace triage plus cluster-scoped Node inventory.',
    permissions: [
      McpResourcePermissionID.PermPods,
      McpResourcePermissionID.PermDeploy,
      McpResourcePermissionID.PermSTS,
      McpResourcePermissionID.PermDS,
      McpResourcePermissionID.PermRS,
      McpResourcePermissionID.PermJobs,
      McpResourcePermissionID.PermCronJobs,
      McpResourcePermissionID.PermSvc,
      McpResourcePermissionID.PermPVC,
      McpResourcePermissionID.PermNodes,
    ],
    requiresClusterScoped: true,
  },
]

export interface GrantDurationOption {
  minutes: number
  label: string
  shortLabel: string
}

export const GRANT_DURATION_OPTIONS: GrantDurationOption[] = [
  { minutes: 15, label: '15 minutes', shortLabel: '15m' },
  { minutes: 30, label: '30 minutes', shortLabel: '30m' },
  { minutes: 60, label: '1 hour', shortLabel: '1h' },
  { minutes: 480, label: '8 hours', shortLabel: '8h' },
]

export const REMOTE_BEARER_DURATION_OPTIONS: GrantDurationOption[] = [
  { minutes: 240, label: '4 hours (default)', shortLabel: '4h' },
  { minutes: 480, label: '8 hours', shortLabel: '8h' },
  { minutes: 1440, label: '24 hours (maximum)', shortLabel: '24h' },
]

/**
 * AgentAccessRow represents either:
 * 1) One distinct underlying McpGrant (never merged by name, never duplicated per credential)
 *    along with its local bridge credential and 0..N bound remote publications, OR
 * 2) An orphaned/unresolved McpRemotePublication whose underlying in-memory grant is no longer live
 *    (e.g. after desktop restart while rmcp_*.meta has not yet expired).
 */
export interface AgentAccessRow {
  /** Stable unique UI key (`grant:<id>` or `orphan:<pubId>`). */
  key: string
  displayName: string
  icon: AgentIconKind
  preset?: McpClientPreset
  connectionKind: AgentConnectionKind
  status: AgentAuthStatus
  statusLabel: string
  unresolvedReason?: string

  grant: McpGrant | null
  grantId: string
  hasLocalCredential: boolean
  remotePublications: McpRemotePublication[]

  clusterId: string
  clusterName: string
  cluster?: Cluster
  environment: string

  allNamespaces: boolean
  namespaces: string[]
  namespaceSummary: string

  permissions: McpResourcePermissionID[]
  permissionTitles: string[]
  permissionSummary: string

  capabilities: McpCapability[]
  capabilityLabels: string[]

  tools: McpTool[]

  effectiveRemainingSec: number
  effectiveExpiresAt?: string
  lastObservedAt?: string
}

export function resolveAgentIcon(preset?: string, label?: string): AgentIconKind {
  const p = (preset ?? '').toLowerCase()
  const l = (label ?? '').toLowerCase()
  if (p.includes('cursor') || l.includes('cursor')) return 'cursor'
  if (p.includes('claude') || l.includes('claude')) return 'claude'
  if (p.includes('codex') || l.includes('codex')) return 'codex'
  if (p.includes('gemini') || l.includes('gemini')) return 'gemini'
  if (p.includes('grok') || l.includes('grok')) return 'grok'
  return 'custom'
}

export function normalizeDisplayName(label?: string, preset?: string): string {
  const trimmed = (label ?? '').trim()
  if (trimmed === 'Grok Build' && preset === McpClientPreset.McpClientGrok) {
    return 'Grok'
  }
  if (trimmed) return trimmed
  if (preset && preset !== McpClientPreset.McpClientCustom) return preset
  return 'Custom agent'
}

export function permissionTitleMap(catalog: McpPermissionGroup[]): Map<string, McpPermissionDefinition> {
  const map = new Map<string, McpPermissionDefinition>()
  for (const group of catalog) {
    for (const perm of group.permissions ?? []) {
      map.set(perm.id, perm)
    }
  }
  return map
}

export function summarizePermissions(
  ids: McpResourcePermissionID[],
  byId: Map<string, McpPermissionDefinition>,
): { titles: string[]; summary: string } {
  const titles = ids.map((id) => byId.get(id)?.title ?? id)
  if (titles.length === 0) return { titles, summary: 'No resources' }
  if (titles.length <= 2) return { titles, summary: titles.join(', ') }
  return {
    titles,
    summary: `${titles[0]}, ${titles[1]} +${titles.length - 2}`,
  }
}

export function capabilityLabelsOf(caps: McpCapability[], allNamespaces: boolean): string[] {
  const out = ['Read-only observe']
  if (allNamespaces || caps.includes(McpCapability.McpCapAllNamespaces)) {
    out.push('All namespaces')
  }
  if (caps.includes(McpCapability.McpCapClusterScopedInventory)) {
    out.push('Cluster-scoped inventory')
  }
  return out
}

export function buildAgentAccessRows(params: {
  grants: McpGrant[]
  publications: McpRemotePublication[]
  activity: McpActivityEntry[]
  catalog: McpPermissionGroup[]
  clusters: Cluster[]
}): AgentAccessRow[] {
  const { grants, publications, activity, catalog, clusters } = params
  const permMap = permissionTitleMap(catalog)
  const clusterById = new Map(clusters.map((c) => [c.id, c]))

  // Index latest observed activity by grantId and publicationId
  const latestByGrant = new Map<string, string>()
  for (const entry of activity) {
    if (!entry.grantId || !entry.at) continue
    const prev = latestByGrant.get(entry.grantId)
    if (!prev || new Date(entry.at).getTime() > new Date(prev).getTime()) {
      latestByGrant.set(entry.grantId, String(entry.at))
    }
  }

  // Group publications by grantId without merging grants
  const pubsByGrant = new Map<string, McpRemotePublication[]>()
  for (const pub of publications) {
    const list = pubsByGrant.get(pub.grantId) ?? []
    list.push(pub)
    pubsByGrant.set(pub.grantId, list)
  }

  const seenGrantIds = new Set<string>()
  const rows: AgentAccessRow[] = []

  for (const g of grants) {
    seenGrantIds.add(g.id)
    const boundPubs = pubsByGrant.get(g.id) ?? []
    const cluster = clusterById.get(g.clusterId)
    const perms = g.permissions ?? []
    const { titles, summary } = summarizePermissions(perms, permMap)
    const caps = g.capabilities ?? []
    const namespaces = g.namespaces ?? []

    const hasLocal = Boolean(g.hasLocalCredential)
    const hasRemote = boundPubs.length > 0
    const connectionKind: AgentConnectionKind =
      hasLocal && hasRemote
        ? 'dual'
        : hasRemote
          ? 'remote'
          : hasLocal
            ? 'local'
            : 'none'

    const grantRem = g.remainingLifetimeS ?? 0
    let effectiveRem = grantRem
    let effectiveExp = g.expiresAt ? String(g.expiresAt) : undefined

    if (!hasLocal && hasRemote) {
      // Remote-only grant: effective credential window is governed by the longest active remote bearer
      const maxPubRem = Math.max(...boundPubs.map((p) => p.remainingTtlSec ?? 0))
      if (maxPubRem > 0 && maxPubRem < effectiveRem) {
        effectiveRem = maxPubRem
        const latest = boundPubs.reduce((a, b) =>
          (a.remainingTtlSec ?? 0) >= (b.remainingTtlSec ?? 0) ? a : b,
        )
        effectiveExp = latest.expiresAt ? String(latest.expiresAt) : effectiveExp
      }
    }

    let status: AgentAuthStatus = 'authorized'
    let statusLabel = 'Authorized'
    if (grantRem <= 0) {
      status = 'expired'
      statusLabel = 'Expired'
    } else if (!hasLocal && !hasRemote) {
      status = 'no_credentials'
      statusLabel = 'No active credentials'
    } else if (effectiveRem <= 300) {
      status = 'expiring'
      statusLabel = 'Expiring soon'
    }

    let lastObserved = g.lastAccessAt ? String(g.lastAccessAt) : latestByGrant.get(g.id)
    for (const pub of boundPubs) {
      if (pub.lastAccessAt) {
        if (!lastObserved || new Date(String(pub.lastAccessAt)).getTime() > new Date(lastObserved).getTime()) {
          lastObserved = String(pub.lastAccessAt)
        }
      }
    }

    const nsSummary = g.allNamespaces
      ? 'All namespaces'
      : namespaces.length <= 2
        ? namespaces.join(', ') || '—'
        : `${namespaces[0]}, ${namespaces[1]} +${namespaces.length - 2}`

    rows.push({
      key: `grant:${g.id}`,
      displayName: normalizeDisplayName(g.clientLabel, g.clientPreset),
      icon: resolveAgentIcon(g.clientPreset, g.clientLabel),
      preset: g.clientPreset,
      connectionKind,
      status,
      statusLabel,
      grant: g,
      grantId: g.id,
      hasLocalCredential: hasLocal,
      remotePublications: boundPubs,
      clusterId: g.clusterId,
      clusterName: g.clusterName || cluster?.name || g.clusterId,
      cluster,
      environment: g.environment || cluster?.environmentKind || '',
      allNamespaces: Boolean(g.allNamespaces),
      namespaces,
      namespaceSummary: nsSummary,
      permissions: perms,
      permissionTitles: titles,
      permissionSummary: summary,
      capabilities: caps,
      capabilityLabels: capabilityLabelsOf(caps, Boolean(g.allNamespaces)),
      tools: g.tools ?? [],
      effectiveRemainingSec: effectiveRem,
      effectiveExpiresAt: effectiveExp,
      lastObservedAt: lastObserved,
    })
  }

  // Surface orphaned/unresolved remote credentials whose grant is no longer live in memory
  for (const pub of publications) {
    if (seenGrantIds.has(pub.grantId)) continue
    const cluster = pub.clusterId ? clusterById.get(pub.clusterId) : undefined
    rows.push({
      key: `orphan:${pub.id}`,
      displayName: normalizeDisplayName(pub.clientLabel),
      icon: resolveAgentIcon(undefined, pub.clientLabel),
      connectionKind: 'remote',
      status: 'unresolved',
      statusLabel: 'Grant unavailable',
      unresolvedReason:
        'This remote bearer references a grant that is no longer active in this session (for example after restarting Biebie Kube). It cannot authorize requests and should be revoked.',
      grant: null,
      grantId: pub.grantId,
      hasLocalCredential: false,
      remotePublications: [pub],
      clusterId: pub.clusterId || '',
      clusterName: cluster?.name || pub.clusterId || 'Unavailable',
      cluster,
      environment: cluster?.environmentKind || '',
      allNamespaces: false,
      namespaces: [],
      namespaceSummary: 'Unavailable',
      permissions: [],
      permissionTitles: [],
      permissionSummary: 'Grant unavailable',
      capabilities: [],
      capabilityLabels: [],
      tools: [],
      effectiveRemainingSec: pub.remainingTtlSec ?? 0,
      effectiveExpiresAt: pub.expiresAt ? String(pub.expiresAt) : undefined,
      lastObservedAt: pub.lastAccessAt ? String(pub.lastAccessAt) : latestByGrant.get(pub.grantId),
    })
  }

  return rows
}

export function formatRemainingDuration(sec?: number): string {
  if (sec == null || sec <= 0) return 'Expired'
  if (sec < 60) return '< 1m left'
  const totalMins = Math.floor(sec / 60)
  if (totalMins < 60) return `${totalMins}m left`
  const hours = Math.floor(totalMins / 60)
  const mins = totalMins % 60
  return mins > 0 ? `${hours}h ${mins}m left` : `${hours}h left`
}

export function formatRelativeActivity(iso?: string): string {
  if (!iso) return 'No requests observed'
  const ts = new Date(iso).getTime()
  if (Number.isNaN(ts)) return 'No requests observed'
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000))
  if (diffSec < 10) return 'Just now'
  if (diffSec < 60) return `${diffSec}s ago`
  const mins = Math.floor(diffSec / 60)
  if (mins < 60) return `${mins}m ago`
  const hours = Math.floor(mins / 60)
  if (hours < 24) return `${hours}h ago`
  return new Date(iso).toLocaleDateString()
}

export interface ToolActionLabel {
  action: string
  tool: string
}

export function describeMcpTool(tool: string): ToolActionLabel {
  switch (tool) {
    case McpTool.McpToolListSharedClusters:
      return { action: 'Listed shared clusters', tool }
    case McpTool.McpToolListResources:
      return { action: 'Listed resources', tool }
    case McpTool.McpToolGetResourceSummary:
      return { action: 'Inspected resource', tool }
    case McpTool.McpToolExplainResource:
      return { action: 'Investigated resource', tool }
    case McpTool.McpToolGetGrantCapabilities:
      return { action: 'Checked its own access', tool }
    case McpTool.McpToolGetRelatedResources:
      return { action: 'Traced related resources', tool }
    case McpTool.McpToolGetResourceEvents:
      return { action: 'Listed resource events', tool }
    case McpTool.McpToolGetResourceMetrics:
      return { action: 'Read resource metrics', tool }
    case McpTool.McpToolGetClusterSummary:
      return { action: 'Reviewed cluster health', tool }
    case McpTool.McpToolGetNodeCapacity:
      return { action: 'Inspected node capacity', tool }
    case McpTool.McpToolGetCertificateHealth:
      return { action: 'Reviewed certificate health', tool }
    case McpTool.McpToolGetGitopsStatus:
      return { action: 'Reviewed GitOps status', tool }
    case McpTool.McpToolGetGitopsDrift:
      return { action: 'Compared GitOps drift', tool }
    default:
      return { action: tool || 'Unknown action', tool }
  }
}

export function describeTransport(transport?: string): string {
  if (transport === 'http') return 'Remote HTTP'
  if (transport === 'bridge') return 'Local stdio'
  return 'Local stdio'
}

export interface GroupedActivityItem {
  id: string
  latest: McpActivityEntry
  count: number
  firstAt: string
  lastAt: string
  entries: McpActivityEntry[]
}

/**
 * Groups consecutive identical failure events (same grant, tool, transport, cluster, namespace, kind, outcome)
 * so noisy retries do not flood the operational table while preserving individual timestamps in details.
 */
export function groupActivityEntries(entries: McpActivityEntry[]): GroupedActivityItem[] {
  const sorted = [...entries].reverse()
  const groups: GroupedActivityItem[] = []

  for (let i = 0; i < sorted.length; i++) {
    const item = sorted[i]!
    const prev = groups[groups.length - 1]
    const isFailure = item.outcome !== 'ok'

    if (
      isFailure &&
      prev &&
      prev.latest.outcome !== 'ok' &&
      prev.latest.grantId === item.grantId &&
      prev.latest.tool === item.tool &&
      (prev.latest.transport ?? '') === (item.transport ?? '') &&
      (prev.latest.clusterId ?? '') === (item.clusterId ?? '') &&
      (prev.latest.namespace ?? '') === (item.namespace ?? '') &&
      (prev.latest.kind ?? '') === (item.kind ?? '') &&
      prev.latest.outcome === item.outcome
    ) {
      prev.count += 1
      prev.firstAt = String(item.at)
      prev.entries.push(item)
      continue
    }

    groups.push({
      id: `${i}-${String(item.at)}-${item.grantId}`,
      latest: item,
      count: 1,
      firstAt: String(item.at),
      lastAt: String(item.at),
      entries: [item],
    })
  }

  return groups
}
