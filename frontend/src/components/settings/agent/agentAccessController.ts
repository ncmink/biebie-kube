import {
  McpAccessMode,
  McpCapability,
  McpClientPreset,
  McpCredentialMode,
  McpResourcePermissionID,
  McpTool,
  type McpGrant,
  type McpGrantInput,
  type McpPermissionGroup,
  type McpRemotePublication,
  type McpRemotePublicationCreated,
} from '@bindings/biebie-kube/internal/domain'
import type { Cluster } from '@/types'
import {
  PERMISSION_PRESETS,
  buildAgentAccessRows,
  permissionTitleMap,
  type AgentAccessRow,
  type PermissionPreset,
} from './agentAccessModel'

export interface AgentRowAvailableActions {
  canCopyLocalConfig: boolean
  canCopyRemoteEndpoint: boolean
  canRotateSingleRemote: boolean
  canIssueLocalInDrawer: boolean
  canIssueRemoteInDrawer: boolean
  canRevokeLocalOnlyInDrawer: boolean
}

/**
 * Computes exact action availability for an AgentAccessRow given global policy & helper state.
 */
export function computeRowAvailableActions(
  row: AgentAccessRow,
  opts: { allowNewGrants: boolean; localHelperUsable: boolean },
): AgentRowAvailableActions {
  const hasGrant = Boolean(row.grant)
  return {
    canCopyLocalConfig: hasGrant && row.hasLocalCredential && opts.localHelperUsable,
    canCopyRemoteEndpoint: hasGrant && row.remotePublications.length > 0,
    canRotateSingleRemote: hasGrant && row.remotePublications.length === 1,
    canIssueLocalInDrawer:
      hasGrant && !row.hasLocalCredential && opts.allowNewGrants && opts.localHelperUsable,
    canIssueRemoteInDrawer: hasGrant && row.remotePublications.length === 0 && opts.allowNewGrants,
    canRevokeLocalOnlyInDrawer:
      hasGrant && row.hasLocalCredential && row.remotePublications.length > 0,
  }
}

export interface WizardAuthorizationDeps {
  createGrant: (input: McpGrantInput) => Promise<McpGrant>
  getClientConfig: (grantId: string) => Promise<{ cursorJson: string }>
  enableRemotePublication: (input: {
    grantId: string
    lifetimeMin: number
  }) => Promise<McpRemotePublicationCreated>
  revokeGrant: (grantId: string) => Promise<boolean>
}

export interface WizardAuthorizationParams {
  displayName: string
  preset: McpClientPreset
  transportKind: 'local' | 'remote'
  clusterId: string
  allNamespaces: boolean
  namespaces: string[]
  permissions: McpResourcePermissionID[]
  clusterScopedAck: boolean
  hasClusterScopedSelection: boolean
  grantDurationMin: number
  remoteDurationMin: number
  productionAck: boolean
}

export interface WizardAuthorizationResult {
  grant: McpGrant
  localJson: string
  remote: McpRemotePublicationCreated | null
}

/**
 * Executes the ConnectAgentWizard grant + transport credential transaction, rolling back
 * ONLY the newly created grant if transport credential provisioning fails.
 */
function buildWizardTools(permissions: string[]): McpTool[] {
  const tools: McpTool[] = [
    McpTool.McpToolListSharedClusters,
    McpTool.McpToolListResources,
    McpTool.McpToolGetResourceSummary,
    McpTool.McpToolExplainResource,
  ]
  const set = new Set(permissions)
  if (set.has('events.read')) {
    tools.push(McpTool.McpToolGetResourceEvents)
  }
  if (set.has('observability.metrics')) {
    tools.push(McpTool.McpToolGetResourceMetrics)
  }
  const relatedPermPrefixes = [
    'workloads.',
    'networking.',
    'storage.',
    'configuration.',
  ]
  if (relatedPermPrefixes.some((p) => [...set].some((id) => id.startsWith(p)))) {
    tools.push(McpTool.McpToolGetRelatedResources)
  }
  tools.push(McpTool.McpToolGetClusterSummary)
  if (set.has('nodes.capacity')) {
    tools.push(McpTool.McpToolGetNodeCapacity)
  }
  if (set.has('cert.health.read')) {
    tools.push(McpTool.McpToolGetCertificateHealth)
  }
  if (set.has('gitops.argocd')) {
    tools.push(McpTool.McpToolGetGitopsStatus)
  }
  if (set.has('gitops.drift')) {
    tools.push(McpTool.McpToolGetGitopsDrift)
  }
  return tools
}

export async function executeWizardAuthorization(
  params: WizardAuthorizationParams,
  deps: WizardAuthorizationDeps,
): Promise<WizardAuthorizationResult> {
  const caps: McpCapability[] = []
  if (params.allNamespaces) caps.push(McpCapability.McpCapAllNamespaces)
  if (params.hasClusterScopedSelection && params.clusterScopedAck) {
    caps.push(McpCapability.McpCapClusterScopedInventory)
  }

  const isLocal = params.transportKind === 'local'
  const input: McpGrantInput = {
    clientLabel: params.displayName.trim(),
    clientPreset: params.preset,
    clusterId: params.clusterId,
    namespaces: params.allNamespaces ? [] : [...params.namespaces],
    allNamespaces: params.allNamespaces,
    tools: buildWizardTools(params.permissions),
    permissions: [...params.permissions],
    capabilities: caps,
    accessMode: McpAccessMode.McpAccessObserve,
    credentialMode: isLocal
      ? McpCredentialMode.McpCredentialModeLocal
      : McpCredentialMode.McpCredentialModeRemote,
    issueLocalToken: isLocal,
    lifetimeMin: params.grantDurationMin,
    dataSharingAck: true,
    productionAck: params.productionAck,
  }

  const createdGrant = await deps.createGrant(input)
  const newlyCreatedGrantId = createdGrant.id

  try {
    if (isLocal) {
      const cfg = await deps.getClientConfig(createdGrant.id)
      return {
        grant: createdGrant,
        localJson: cfg.cursorJson,
        remote: null,
      }
    }

    const effectiveRemoteMin = Math.min(params.grantDurationMin, params.remoteDurationMin)
    const remoteCreated = await deps.enableRemotePublication({
      grantId: createdGrant.id,
      lifetimeMin: effectiveRemoteMin,
    })
    return {
      grant: createdGrant,
      localJson: '',
      remote: remoteCreated,
    }
  } catch (err) {
    if (newlyCreatedGrantId) {
      await deps.revokeGrant(newlyCreatedGrantId)
    }
    throw err
  }
}

/**
 * Resolves a permission preset against the implemented grantable catalog without
 * silently adding unimplemented permissions.
 */
export function resolvePresetSelection(
  preset: PermissionPreset,
  catalog: McpPermissionGroup[],
): { selected: McpResourcePermissionID[]; clusterScopedAck: boolean } {
  const implementedOnly = catalog.map((g) => ({
    ...g,
    permissions: (g.permissions ?? []).filter((p) => p.implemented),
  }))
  const byId = permissionTitleMap(implementedOnly)
  const selected = preset.permissions.filter((id) => byId.has(id))
  return {
    selected,
    clusterScopedAck: preset.requiresClusterScoped,
  }
}

export { PERMISSION_PRESETS, buildAgentAccessRows, type McpGrant, type McpRemotePublication, type Cluster }
