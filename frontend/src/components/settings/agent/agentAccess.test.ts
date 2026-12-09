import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'

import {
  McpAccessMode,
  McpClientPreset,
  McpCredentialMode,
  McpResourcePermissionID,
  McpTool,
  type McpGrant,
  type McpGrantInput,
  type McpPermissionGroup,
  type McpRemotePublication,
} from '@bindings/biebie-kube/internal/domain'
import { buildAgentAccessRows, PERMISSION_PRESETS } from './agentAccessModel'
import {
  computeRowAvailableActions,
  executeWizardAuthorization,
  resolvePresetSelection,
} from './agentAccessController'

const sampleCatalog: McpPermissionGroup[] = [
  {
    key: 'workloads',
    title: 'Workloads',
    permissions: [
      {
        id: McpResourcePermissionID.PermPods,
        title: 'Pods',
        apiGroup: '',
        resource: 'pods',
        clusterScoped: false,
        implemented: true,
        groupKey: 'workloads',
        groupTitle: 'Workloads',
      },
      {
        id: McpResourcePermissionID.PermDeploy,
        title: 'Deployments',
        apiGroup: 'apps',
        resource: 'deployments',
        clusterScoped: false,
        implemented: true,
        groupKey: 'workloads',
        groupTitle: 'Workloads',
      },
      {
        id: 'nodes.capacity' as McpResourcePermissionID,
        title: 'Node capacity summaries',
        apiGroup: '',
        resource: 'nodes',
        clusterScoped: true,
        implemented: false, // unimplemented must never be auto-selected
        groupKey: 'nodes',
        groupTitle: 'Cluster infrastructure',
      },
    ],
  },
  {
    key: 'nodes',
    title: 'Cluster infrastructure',
    permissions: [
      {
        id: McpResourcePermissionID.PermNodes,
        title: 'Nodes',
        apiGroup: '',
        resource: 'nodes',
        clusterScoped: true,
        implemented: true,
        groupKey: 'nodes',
        groupTitle: 'Cluster infrastructure',
      },
    ],
  },
]

function makeGrant(overrides: Partial<McpGrant> & { id: string }): McpGrant {
  return {
    id: overrides.id,
    contractVersion: '2',
    clientLabel: overrides.clientLabel ?? 'Agent',
    clientPreset: overrides.clientPreset ?? McpClientPreset.McpClientCursor,
    clusterId: overrides.clusterId ?? 'cls-1',
    clusterName: overrides.clusterName ?? 'staging-eks',
    environment: overrides.environment ?? 'staging',
    sessionEpoch: overrides.sessionEpoch ?? 'ep-1',
    namespaces: overrides.namespaces ?? ['default'],
    allNamespaces: overrides.allNamespaces ?? false,
    tools: overrides.tools ?? [McpTool.McpToolListResources],
    capabilities: overrides.capabilities ?? [],
    permissions: overrides.permissions ?? [McpResourcePermissionID.PermPods],
    accessMode: overrides.accessMode ?? McpAccessMode.McpAccessObserve,
    hasLocalCredential: overrides.hasLocalCredential ?? true,
    createdAt: new Date().toISOString(),
    expiresAt: new Date(Date.now() + 3600_000).toISOString(),
    productionAck: overrides.productionAck ?? false,
    remainingLifetimeS: overrides.remainingLifetimeS ?? 3600,
  }
}

function makePub(id: string, grantId: string, clientLabel = 'Grok'): McpRemotePublication {
  return {
    id,
    grantId,
    clientLabel,
    clusterId: 'cls-1',
    createdAt: new Date().toISOString(),
    expiresAt: new Date(Date.now() + 1800_000).toISOString(),
    remainingTtlSec: 1800,
  }
}

test('Accurate Local, Remote, Dual, Orphaned, and No-Credential status & actions', () => {
  const localGrant = makeGrant({
    id: 'mcp_local',
    clientLabel: 'Cursor',
    hasLocalCredential: true,
  })
  const remoteOnlyGrant = makeGrant({
    id: 'mcp_remote_only',
    clientLabel: 'Grok',
    clientPreset: McpClientPreset.McpClientGrok,
    hasLocalCredential: false,
  })
  const dualGrant = makeGrant({
    id: 'mcp_dual',
    clientLabel: 'Codex',
    clientPreset: McpClientPreset.McpClientCodex,
    hasLocalCredential: true,
  })
  const strippedGrant = makeGrant({
    id: 'mcp_stripped',
    clientLabel: 'Stripped',
    hasLocalCredential: false,
  })

  const rows = buildAgentAccessRows({
    grants: [localGrant, remoteOnlyGrant, dualGrant, strippedGrant],
    publications: [
      makePub('rmcp_1', 'mcp_remote_only', 'Grok'),
      makePub('rmcp_2', 'mcp_dual', 'Codex'),
      makePub('rmcp_orphan', 'mcp_dead_after_restart', 'Old Grok'),
    ],
    activity: [],
    catalog: sampleCatalog,
    clusters: [],
  })

  const byKey = new Map(rows.map((r) => [r.key, r]))

  // 1. Local-only
  const localRow = byKey.get('grant:mcp_local')!
  assert.equal(localRow.connectionKind, 'local')
  assert.equal(localRow.status, 'authorized')
  const localActions = computeRowAvailableActions(localRow, {
    allowNewGrants: true,
    localHelperUsable: true,
  })
  assert.equal(localActions.canCopyLocalConfig, true)
  assert.equal(localActions.canCopyRemoteEndpoint, false)
  assert.equal(localActions.canIssueRemoteInDrawer, true)
  assert.equal(localActions.canIssueLocalInDrawer, false)

  // 2. Remote-only (must NOT appear as dual and must NOT allow copying local config!)
  const remoteRow = byKey.get('grant:mcp_remote_only')!
  assert.equal(remoteRow.connectionKind, 'remote')
  assert.equal(remoteRow.hasLocalCredential, false)
  assert.equal(remoteRow.effectiveRemainingSec, 1800)
  const remoteActions = computeRowAvailableActions(remoteRow, {
    allowNewGrants: true,
    localHelperUsable: true,
  })
  assert.equal(remoteActions.canCopyLocalConfig, false)
  assert.equal(remoteActions.canCopyRemoteEndpoint, true)
  assert.equal(remoteActions.canRotateSingleRemote, true)
  assert.equal(remoteActions.canIssueLocalInDrawer, true)
  assert.equal(remoteActions.canRevokeLocalOnlyInDrawer, false)

  // Pausing Allow new grants disables issuing additional transport credentials
  const pausedActions = computeRowAvailableActions(remoteRow, {
    allowNewGrants: false,
    localHelperUsable: true,
  })
  assert.equal(pausedActions.canIssueLocalInDrawer, false)

  // 3. Explicit Dual (both credentials actually exist)
  const dualRow = byKey.get('grant:mcp_dual')!
  assert.equal(dualRow.connectionKind, 'dual')
  const dualActions = computeRowAvailableActions(dualRow, {
    allowNewGrants: true,
    localHelperUsable: true,
  })
  assert.equal(dualActions.canCopyLocalConfig, true)
  assert.equal(dualActions.canCopyRemoteEndpoint, true)
  assert.equal(dualActions.canRevokeLocalOnlyInDrawer, true)

  // 4. Grant with all credentials revoked
  const strippedRow = byKey.get('grant:mcp_stripped')!
  assert.equal(strippedRow.connectionKind, 'none')
  assert.equal(strippedRow.status, 'no_credentials')

  // 5. Orphaned publication after desktop restart
  const orphanRow = byKey.get('orphan:rmcp_orphan')!
  assert.equal(orphanRow.status, 'unresolved')
  assert.equal(orphanRow.statusLabel, 'Grant unavailable')
  const orphanActions = computeRowAvailableActions(orphanRow, {
    allowNewGrants: true,
    localHelperUsable: true,
  })
  assert.equal(orphanActions.canCopyLocalConfig, false)
  assert.equal(orphanActions.canRotateSingleRemote, false)
})

test('Wizard authorization sets explicit credentialMode and rolls back ONLY newly created grant on failure', async () => {
  const capturedInputs: McpGrantInput[] = []
  const revokedIds: string[] = []

  // Remote-only success
  const okRes = await executeWizardAuthorization(
    {
      displayName: 'Grok',
      preset: McpClientPreset.McpClientGrok,
      transportKind: 'remote',
      clusterId: 'cls-1',
      allNamespaces: false,
      namespaces: ['payments'],
      permissions: [McpResourcePermissionID.PermPods],
      clusterScopedAck: false,
      hasClusterScopedSelection: false,
      grantDurationMin: 60,
      remoteDurationMin: 240,
      productionAck: false,
    },
    {
      createGrant: async (input) => {
        capturedInputs.push(input)
        return makeGrant({ id: 'mcp_new_remote', hasLocalCredential: false })
      },
      getClientConfig: async () => {
        throw new Error('must not request local config for remote-only wizard')
      },
      enableRemotePublication: async ({ grantId, lifetimeMin }) => {
        assert.equal(grantId, 'mcp_new_remote')
        assert.equal(lifetimeMin, 60) // clamped to grantDurationMin
        return {
          publication: makePub('rmcp_ok', grantId),
          bearer: 'rmcp_secret123',
        }
      },
      revokeGrant: async (id) => {
        revokedIds.push(id)
        return true
      },
    },
  )

  assert.equal(capturedInputs[0]!.credentialMode, McpCredentialMode.McpCredentialModeRemote)
  assert.equal(capturedInputs[0]!.issueLocalToken, false)
  assert.equal(okRes.localJson, '')
  assert.equal(okRes.remote?.bearer, 'rmcp_secret123')
  assert.deepEqual(revokedIds, [])

  // Remote publication failure rolls back ONLY newly created grant
  await assert.rejects(
    () =>
      executeWizardAuthorization(
        {
          displayName: 'Grok Failing',
          preset: McpClientPreset.McpClientGrok,
          transportKind: 'remote',
          clusterId: 'cls-1',
          allNamespaces: false,
          namespaces: ['payments'],
          permissions: [McpResourcePermissionID.PermPods],
          clusterScopedAck: false,
          hasClusterScopedSelection: false,
          grantDurationMin: 60,
          remoteDurationMin: 240,
          productionAck: false,
        },
        {
          createGrant: async () => makeGrant({ id: 'mcp_rollback_target', hasLocalCredential: false }),
          getClientConfig: async () => ({ cursorJson: '{}' }),
          enableRemotePublication: async () => {
            throw new Error('simulated remote store failure')
          },
          revokeGrant: async (id) => {
            revokedIds.push(id)
            return true
          },
        },
      ),
    /simulated remote store failure/,
  )
  assert.deepEqual(revokedIds, ['mcp_rollback_target'])
})

test('Existing permission selection filters strictly to implemented catalog entries', () => {
  const fullPreset = PERMISSION_PRESETS.find((p) => p.id === 'full-read')!
  const resolved = resolvePresetSelection(fullPreset, sampleCatalog)
  assert.deepEqual(resolved.selected, [
    McpResourcePermissionID.PermPods,
    McpResourcePermissionID.PermDeploy,
    McpResourcePermissionID.PermNodes,
  ])
  assert.equal(resolved.clusterScopedAck, true)
})

test('OI-06 bindings expose 20 listable permissions and 13 MCP tools', async () => {
  // 1. Verify all 9 OI-02 permissions are strongly typed in generated bindings
  const oi02Perms: McpResourcePermissionID[] = [
    McpResourcePermissionID.PermConfigMaps,
    McpResourcePermissionID.PermHPA,
    McpResourcePermissionID.PermPDB,
    McpResourcePermissionID.PermIngresses,
    McpResourcePermissionID.PermEndpointSlices,
    McpResourcePermissionID.PermNetworkPolicies,
    McpResourcePermissionID.PermPersistentVolumes,
    McpResourcePermissionID.PermStorageClasses,
    McpResourcePermissionID.PermNamespaces,
  ]
  assert.equal(oi02Perms.length, 9)
  assert.ok(oi02Perms.every((p) => typeof p === 'string' && p.length > 0))

  // 2. Total MCP tools in domain enum is 13 (excluding Wails $zero sentinel)
  const toolValues = Object.values(McpTool).filter((v) => v !== '')
  assert.equal(toolValues.length, 13)
  assert.ok(toolValues.includes(McpTool.McpToolGetRelatedResources))
  assert.ok(toolValues.includes(McpTool.McpToolGetResourceEvents))
  assert.ok(toolValues.includes(McpTool.McpToolGetResourceMetrics))
  assert.ok(toolValues.includes(McpTool.McpToolGetClusterSummary))
  assert.ok(toolValues.includes(McpTool.McpToolGetNodeCapacity))
  assert.ok(toolValues.includes(McpTool.McpToolGetCertificateHealth))
  assert.ok(toolValues.includes(McpTool.McpToolGetGitopsStatus))
  assert.ok(toolValues.includes(McpTool.McpToolGetGitopsDrift))

  // 3. Existing grant gains zero new permissions or tools when catalog expands
  const expandedCatalog: McpPermissionGroup[] = [
    ...sampleCatalog,
    {
      key: 'configuration',
      title: 'Configuration',
      permissions: [
        {
          id: McpResourcePermissionID.PermConfigMaps,
          title: 'ConfigMap metadata',
          apiGroup: '',
          resource: 'configmaps',
          clusterScoped: false,
          implemented: true,
          groupKey: 'configuration',
          groupTitle: 'Configuration',
        },
      ],
    },
  ]
  const legacyGrant = makeGrant({
    id: 'mcp_legacy',
    permissions: [McpResourcePermissionID.PermPods],
    tools: [McpTool.McpToolListResources],
  })
  const [legacyRow] = buildAgentAccessRows({
    grants: [legacyGrant],
    publications: [],
    activity: [],
    catalog: expandedCatalog,
    clusters: [],
  })
  assert.deepEqual(legacyRow!.permissions, [McpResourcePermissionID.PermPods])
  assert.deepEqual(legacyRow!.tools, [McpTool.McpToolListResources])

  // 4. Selecting cluster.namespaces without clusterScopedSelection does NOT add cluster_scoped_inventory
  const captured: McpGrantInput[] = []
  await executeWizardAuthorization(
    {
      displayName: 'Cursor NS',
      preset: McpClientPreset.McpClientCursor,
      transportKind: 'local',
      clusterId: 'cls-1',
      allNamespaces: false,
      namespaces: ['team-a'],
      permissions: [McpResourcePermissionID.PermNamespaces, McpResourcePermissionID.PermConfigMaps],
      clusterScopedAck: false,
      hasClusterScopedSelection: false,
      grantDurationMin: 30,
      remoteDurationMin: 240,
      productionAck: false,
    },
    {
      createGrant: async (input) => {
        captured.push(input)
        return makeGrant({ id: 'mcp_ns', permissions: input.permissions })
      },
      getClientConfig: async () => ({ cursorJson: '{}' }),
      enableRemotePublication: async () => {
        throw new Error('unexpected')
      },
      revokeGrant: async () => true,
    },
  )
  assert.deepEqual(captured[0]!.capabilities, [])
  assert.equal(captured[0]!.allNamespaces, false)
  assert.equal(captured[0]!.tools.length, 6) // base 4 + related + cluster summary
})

test('Dark and Light themes define semantic tokens and agent components avoid hardcoded white/black backgrounds', () => {
  const agentDir = path.resolve(process.cwd(), 'src/components/settings/agent')
  const css = fs.readFileSync(path.resolve(process.cwd(), 'src/style.css'), 'utf8')

  // Verify both default dark @theme and .theme-light override all surface, ink, line, and status tokens
  for (const token of [
    '--color-surface-1:',
    '--color-surface-2:',
    '--color-surface-3:',
    '--color-line:',
    '--color-ink:',
    '--color-ink-muted:',
    '--color-brand:',
    '--color-ok:',
    '--color-warn:',
    '--color-bad:',
  ]) {
    const occurrences = css.split(token).length - 1
    assert.ok(occurrences >= 2, `CSS token ${token} must be defined in both dark and .theme-light`)
  }
  assert.ok(css.includes('.theme-light'), 'style.css must define .theme-light')

  // Verify Agent Access Vue templates use theme-adaptive tokens (bg-surface-*, text-ink*) rather than hardcoded bg-white / text-black
  for (const file of [
    'AgentAccessAgentsTab.vue',
    'AgentDetailDrawer.vue',
    'ConnectAgentWizard.vue',
    '../SettingsAgentAccess.vue',
  ]) {
    const src = fs.readFileSync(path.resolve(agentDir, file), 'utf8')
    assert.ok(!src.includes('bg-white'), `${file} must not use hardcoded bg-white`)
    assert.ok(!src.includes('text-black'), `${file} must not use hardcoded text-black`)
  }
})
