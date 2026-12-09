<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { McpService } from '@bindings/biebie-kube'
import {
  McpRemoteTransportState,
  type McpActivityEntry,
  type McpGrant,
  type McpOverview,
  type McpPermissionGroup,
  type McpRemotePublication,
  type McpRemoteSettings,
  type McpRemoteTransportOverview,
} from '@bindings/biebie-kube/internal/domain'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { copyToClipboard, message } from '@/api'
import { useClusterStore } from '@/stores/clusters'
import { useUIStore } from '@/stores/ui'
import AgentAccessActivityTab from './agent/AgentAccessActivityTab.vue'
import AgentAccessAgentsTab from './agent/AgentAccessAgentsTab.vue'
import AgentAccessConnectionsTab from './agent/AgentAccessConnectionsTab.vue'
import AgentAccessPolicyBar from './agent/AgentAccessPolicyBar.vue'
import AgentDetailDrawer from './agent/AgentDetailDrawer.vue'
import ConnectAgentWizard from './agent/ConnectAgentWizard.vue'
import TunnelSetupDialog from './agent/TunnelSetupDialog.vue'
import { buildAgentAccessRows, type AgentAccessRow } from './agent/agentAccessModel'

type SubTab = 'agents' | 'connections' | 'activity'

const clusters = useClusterStore()
const ui = useUIStore()

const activeSubTab = ref<SubTab>('agents')
const loading = ref(true)

const overview = ref<McpOverview | null>(null)
const catalog = ref<McpPermissionGroup[]>([])
const grants = ref<McpGrant[]>([])
const activity = ref<McpActivityEntry[]>([])
const remoteOverview = ref<McpRemoteTransportOverview | null>(null)
const remotePubs = ref<McpRemotePublication[]>([])
const remoteSettings = ref<McpRemoteSettings>({
  httpEnabled: false,
  listenHost: '127.0.0.1',
  listenPort: 17890,
  publicHttpsHost: '',
})

// Modals & Drawers
const wizardOpen = ref(false)
const tunnelGuideOpen = ref(false)
const inspectedKey = ref<string | null>(null)

// Transient one-time revealed bearer (never persisted; cleared on close/refresh of drawer)
const revealedBearer = ref<{ publicationId: string; bearer: string } | null>(null)

// Confirmation dialogs for destructive revocations
const revokeTarget = ref<AgentAccessRow | null>(null)
const revokeAllConfirmOpen = ref(false)

let pollTimer: number | undefined

const agentRows = computed<AgentAccessRow[]>(() =>
  buildAgentAccessRows({
    grants: grants.value,
    publications: remotePubs.value,
    activity: activity.value,
    catalog: catalog.value,
    clusters: clusters.clusters,
  }),
)

const inspectedRow = computed<AgentAccessRow | null>(
  () => agentRows.value.find((r) => r.key === inspectedKey.value) ?? null,
)

const effectiveRemoteEndpoint = computed(() => {
  if (remoteOverview.value?.publicEndpoint) return remoteOverview.value.publicEndpoint
  return remoteOverview.value?.localEndpoint || 'http://127.0.0.1:17890/mcp'
})

const connectionSummaryBadge = computed(() => {
  const localOk = overview.value?.helperAvailable
  const remoteListening = remoteOverview.value?.state === McpRemoteTransportState.McpRemoteListening
  if (localOk && remoteListening) return 'Local + Remote active'
  if (remoteListening) return 'Remote active'
  if (localOk) return 'Local ready'
  return 'Check connections'
})

const revokeRowDetail = computed(() => {
  const row = revokeTarget.value
  if (!row) return ''
  if (!row.grant && row.remotePublications.length > 0) {
    return `Remove the unresolved remote credential for "${row.displayName}"?`
  }
  const pubCount = row.remotePublications.length
  if (row.hasLocalCredential && pubCount > 0) {
    return `Revoke the access grant for "${row.displayName}" on ${row.clusterName}? This immediately invalidates its local stdio credential and ${pubCount} bound remote HTTP bearer credential(s).`
  }
  if (pubCount > 0) {
    return `Revoke the access grant for "${row.displayName}" on ${row.clusterName}? This immediately invalidates ${pubCount} bound remote HTTP bearer credential(s).`
  }
  if (row.hasLocalCredential) {
    return `Revoke the access grant for "${row.displayName}" on ${row.clusterName}? Its local stdio helper token will stop working immediately.`
  }
  return `Revoke the access grant for "${row.displayName}" on ${row.clusterName}?`
})

const revokeAllDetail = computed(() => {
  const gCount = grants.value.length
  const pCount = remotePubs.value.length
  return `This will immediately revoke ${gCount} active grant${gCount === 1 ? '' : 's'} and ${pCount} remote HTTP credential${pCount === 1 ? '' : 's'} across all clusters. Connected AI clients will lose access right away.`
})

async function refresh() {
  const [ov, gs, act, remOv, remPs, remSet] = await Promise.all([
    McpService.McpOverview(),
    McpService.ListMcpGrants(),
    McpService.ListMcpActivity(),
    McpService.McpRemoteTransportOverview(),
    McpService.ListMcpRemotePublications(),
    McpService.McpRemoteSettings(),
  ])
  overview.value = ov
  grants.value = gs ?? []
  activity.value = act ?? []
  remoteOverview.value = remOv
  remotePubs.value = remPs ?? []
  remoteSettings.value = remSet
}

onMounted(async () => {
  loading.value = true
  try {
    if (!clusters.clusters.length) {
      await clusters.load()
    }
    catalog.value = (await McpService.McpPermissionCatalog()) ?? []
    await refresh()
  } catch (err) {
    ui.say(message(err), 'bad')
  } finally {
    loading.value = false
  }
  pollTimer = window.setInterval(() => {
    void refresh()
  }, 10_000)
})

onBeforeUnmount(() => {
  window.clearInterval(pollTimer)
  revealedBearer.value = null
})

function openInspect(row: AgentAccessRow) {
  revealedBearer.value = null
  inspectedKey.value = row.key
}

function closeInspect() {
  revealedBearer.value = null
  inspectedKey.value = null
}

async function copyText(label: string, text: string) {
  if (!text || !(await copyToClipboard(text))) {
    ui.say('Could not copy to clipboard.', 'bad')
    return
  }
  ui.say(`${label} copied.`, 'ok')
}

async function copyLocalConfig(grantId: string) {
  try {
    const cfg = await McpService.McpClientConfig(grantId)
    await copyText('Client configuration', cfg.cursorJson)
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function handleCopySetup(row: AgentAccessRow) {
  if (!row.grant) return
  if (row.connectionKind === 'remote') {
    await copyText('Remote endpoint', effectiveRemoteEndpoint.value)
    return
  }
  if (row.connectionKind === 'local') {
    await copyLocalConfig(row.grant.id)
    return
  }
  if (row.connectionKind === 'dual') {
    if (overview.value && !overview.value.helperAvailable) {
      await copyText('Remote endpoint', effectiveRemoteEndpoint.value)
      return
    }
    if (remoteOverview.value?.publicEndpoint) {
      await copyText('Remote endpoint', remoteOverview.value.publicEndpoint)
    } else {
      await copyLocalConfig(row.grant.id)
    }
  }
}

async function issueLocalFromDrawer(grantId: string) {
  try {
    await McpService.IssueMcpLocalCredential(grantId)
    await refresh()
    await copyLocalConfig(grantId)
    ui.say('Local stdio credential issued and client configuration copied.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function revokeLocalFromDrawer(grantId: string) {
  try {
    const ok = await McpService.RevokeMcpLocalCredential(grantId)
    if (!ok) {
      ui.say('Local stdio credential already ended.', 'bad')
      return
    }
    await refresh()
    ui.say('Local stdio credential revoked. Underlying grant and remote bearer remain active.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function issueRemoteFromDrawer(grantId: string, lifetimeMin: number) {
  try {
    const created = await McpService.EnableMcpRemotePublication({
      grantId,
      lifetimeMin,
    })
    revealedBearer.value = {
      publicationId: created.publication.id,
      bearer: created.bearer,
    }
    await refresh()
    ui.say('Remote bearer issued — copy it now.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function rotateRemoteCredential(publicationId: string, openRow?: AgentAccessRow) {
  try {
    const rotated = await McpService.RotateMcpRemotePublication(publicationId)
    revealedBearer.value = {
      publicationId: rotated.publication.id,
      bearer: rotated.bearer,
    }
    if (openRow) {
      inspectedKey.value = openRow.key
    }
    await refresh()
    ui.say('Remote bearer rotated — copy the new secret now.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function revokeSingleRemoteCredential(publicationId: string) {
  try {
    const ok = await McpService.RevokeMcpRemotePublication(publicationId)
    if (!ok) {
      ui.say('Remote credential already ended.', 'bad')
      return
    }
    if (revealedBearer.value?.publicationId === publicationId) {
      revealedBearer.value = null
    }
    await refresh()
    ui.say('Remote credential revoked. Underlying grant remains active.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

function requestRevokeRow(row: AgentAccessRow) {
  revokeTarget.value = row
}

async function confirmRevokeRow() {
  const row = revokeTarget.value
  revokeTarget.value = null
  if (!row) return

  try {
    if (row.grant) {
      const ok = await McpService.RevokeMcpGrant(row.grant.id)
      if (!ok) {
        ui.say('Grant already ended.', 'bad')
      } else {
        ui.say(`Revoked access for ${row.displayName}.`, 'ok')
      }
    } else {
      for (const pub of row.remotePublications) {
        await McpService.RevokeMcpRemotePublication(pub.id)
      }
      ui.say(`Removed credential for ${row.displayName}.`, 'ok')
    }
    if (inspectedKey.value === row.key) {
      closeInspect()
    }
    await refresh()
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function confirmRevokeAll() {
  revokeAllConfirmOpen.value = false
  try {
    await McpService.RevokeAllMcpGrants()
    // Also clean up any orphaned remote credentials whose grants were already gone
    for (const pub of remotePubs.value) {
      await McpService.RevokeMcpRemotePublication(pub.id)
    }
    closeInspect()
    await refresh()
    ui.say('All agent grants and remote credentials revoked.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function toggleAllowNewGrants(enabled: boolean) {
  try {
    await McpService.SetMcpEnabled(enabled)
    await refresh()
    ui.say(enabled ? 'New agent grants allowed.' : 'New agent grants paused.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function toggleRemoteListener(enabled: boolean) {
  const next: McpRemoteSettings = { ...remoteSettings.value, httpEnabled: enabled }
  try {
    await McpService.SetMcpRemoteSettings(next)
    await refresh()
    ui.say(enabled ? 'Remote MCP loopback listener started.' : 'Remote MCP listener stopped.', 'ok')
  } catch (err) {
    await refresh()
    ui.say(message(err), 'bad')
  }
}

async function saveRemoteHostname(hostname: string) {
  const next: McpRemoteSettings = { ...remoteSettings.value, publicHttpsHost: hostname }
  try {
    await McpService.SetMcpRemoteSettings(next)
    await refresh()
    ui.say(hostname ? 'Public HTTPS hostname saved.' : 'Public HTTPS hostname cleared.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}
</script>

<template>
  <section class="space-y-4 text-sm">
    <!-- Top Header + Primary Action -->
    <header class="flex flex-wrap items-start justify-between gap-3">
      <div class="space-y-1">
        <h2 class="text-base font-semibold text-ink">Agent Access</h2>
        <p class="max-w-xl text-xs leading-relaxed text-ink-muted">
          Grant AI agents scoped, read-only visibility into your clusters. Biebie Kube enforces permissions; kubeconfigs and Secrets never leave this app.
        </p>
      </div>

      <button
        type="button"
        class="rounded-lg bg-brand px-3.5 py-1.5 text-xs font-semibold text-surface-1 hover:bg-brand-strong disabled:cursor-not-allowed disabled:opacity-40"
        :disabled="!overview?.enabled"
        :title="!overview?.enabled ? 'Enable Allow new grants in Access policy below to connect an agent' : undefined"
        @click="wizardOpen = true"
      >
        Connect agent
      </button>
    </header>

    <!-- Internal Navigation Sub-tabs: Agents (default) | Connections | Activity -->
    <div class="flex items-center justify-between border-b border-line">
      <nav class="flex items-center gap-1" aria-label="Agent Access views">
        <button
          type="button"
          class="flex items-center gap-1.5 border-b-2 px-3 py-2 text-xs font-medium transition-colors"
          :class="
            activeSubTab === 'agents'
              ? 'border-brand text-brand'
              : 'border-transparent text-ink-muted hover:text-ink'
          "
          @click="activeSubTab = 'agents'"
        >
          <span>Agents</span>
          <span class="rounded-full bg-surface-3 px-1.5 py-0.2 text-[10px] text-ink-muted">
            {{ agentRows.length }}
          </span>
        </button>

        <button
          type="button"
          class="flex items-center gap-1.5 border-b-2 px-3 py-2 text-xs font-medium transition-colors"
          :class="
            activeSubTab === 'connections'
              ? 'border-brand text-brand'
              : 'border-transparent text-ink-muted hover:text-ink'
          "
          @click="activeSubTab = 'connections'"
        >
          <span>Connections</span>
          <span class="rounded bg-surface-3 px-1.5 py-0.2 text-[10px] text-ink-faint">
            {{ connectionSummaryBadge }}
          </span>
        </button>

        <button
          type="button"
          class="flex items-center gap-1.5 border-b-2 px-3 py-2 text-xs font-medium transition-colors"
          :class="
            activeSubTab === 'activity'
              ? 'border-brand text-brand'
              : 'border-transparent text-ink-muted hover:text-ink'
          "
          @click="activeSubTab = 'activity'"
        >
          <span>Activity</span>
          <span v-if="activity.length" class="rounded-full bg-surface-3 px-1.5 py-0.2 text-[10px] text-ink-muted">
            {{ activity.length }}
          </span>
        </button>
      </nav>
    </div>

    <!-- Active Sub-tab Content -->
    <AgentAccessAgentsTab
      v-if="activeSubTab === 'agents'"
      :rows="agentRows"
      :can-connect="Boolean(overview?.enabled)"
      :loading="loading"
      :remote-endpoint="remoteOverview?.state === McpRemoteTransportState.McpRemoteListening ? effectiveRemoteEndpoint : undefined"
      @connect="wizardOpen = true"
      @inspect="openInspect"
      @copy-config="handleCopySetup"
      @rotate-remote="(pubId, row) => rotateRemoteCredential(pubId, row)"
      @revoke-row="requestRevokeRow"
    />

    <AgentAccessConnectionsTab
      v-else-if="activeSubTab === 'connections'"
      :overview="overview"
      :remote-overview="remoteOverview"
      :remote-settings="remoteSettings"
      @toggle-remote-listener="toggleRemoteListener"
      @save-hostname="saveRemoteHostname"
      @copy-text="copyText"
      @open-tunnel-guide="tunnelGuideOpen = true"
    />

    <AgentAccessActivityTab
      v-else-if="activeSubTab === 'activity'"
      :activity="activity"
      :clusters="clusters.clusters"
    />

    <!-- Global Access Policy Controls -->
    <AgentAccessPolicyBar
      :allow-new-grants="Boolean(overview?.enabled)"
      :active-grant-count="grants.length"
      :remote-credential-count="remotePubs.length"
      @toggle-allow-new-grants="toggleAllowNewGrants"
      @request-revoke-all="revokeAllConfirmOpen = true"
    />

    <!-- 4-Step Connect Agent Wizard -->
    <ConnectAgentWizard
      :open="wizardOpen"
      :catalog="catalog"
      :overview="overview"
      :remote-overview="remoteOverview"
      :remote-settings="remoteSettings"
      @close="wizardOpen = false"
      @created="refresh"
    />

    <!-- Agent Permissions & Credentials Detail Modal -->
    <AgentDetailDrawer
      :row="inspectedRow"
      :allow-new-grants="Boolean(overview?.enabled)"
      :local-helper-usable="Boolean(overview?.helperAvailable)"
      :remote-endpoint-url="effectiveRemoteEndpoint"
      :local-endpoint-url="remoteOverview?.localEndpoint || 'http://127.0.0.1:17890/mcp'"
      :revealed-bearer="revealedBearer"
      @close="closeInspect"
      @copy-local-config="copyLocalConfig"
      @copy-text="copyText"
      @issue-local-credential="issueLocalFromDrawer"
      @revoke-local-credential="revokeLocalFromDrawer"
      @issue-remote-credential="issueRemoteFromDrawer"
      @rotate-remote-credential="(pubId) => rotateRemoteCredential(pubId)"
      @revoke-remote-credential="revokeSingleRemoteCredential"
      @revoke-grant="requestRevokeRow"
    />

    <!-- Manual Tobiro & External Tunnel Guide -->
    <TunnelSetupDialog
      :open="tunnelGuideOpen"
      :listen-host="remoteOverview?.listenHost || '127.0.0.1'"
      :listen-port="remoteOverview?.listenPort || 17890"
      :public-https-host="remoteSettings.publicHttpsHost"
      @close="tunnelGuideOpen = false"
    />

    <!-- Confirm Revoke Single Grant / Row -->
    <ConfirmDialog
      :open="Boolean(revokeTarget)"
      :title="revokeTarget?.grant ? `Revoke ${revokeTarget.displayName}?` : `Remove ${revokeTarget?.displayName} credential?`"
      :detail="revokeRowDetail"
      :cluster="revokeTarget?.cluster"
      :confirm-label="revokeTarget?.grant ? 'Revoke grant' : 'Remove credential'"
      @cancel="revokeTarget = null"
      @confirm="confirmRevokeRow"
    />

    <!-- Confirm Revoke All Access -->
    <ConfirmDialog
      :open="revokeAllConfirmOpen"
      title="Revoke all AI agent access?"
      :detail="revokeAllDetail"
      confirm-label="Revoke all access"
      @cancel="revokeAllConfirmOpen = false"
      @confirm="confirmRevokeAll"
    />
  </section>
</template>
