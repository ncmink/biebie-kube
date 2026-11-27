<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'

import { api, message } from '@/api'
import { McpService } from '@bindings/biebie-kube'
import {
  McpCapability,
  McpTool,
  McpAccessMode,
  McpClientPreset,
  McpResourcePermissionID,
  type McpActivityEntry,
  type McpGrant,
  type McpGrantInput,
  type McpOverview,
  type McpPermissionDefinition,
  type McpPermissionGroup,
} from '@bindings/biebie-kube/internal/domain'
import { useClusterStore } from '@/stores/clusters'
import { useUIStore } from '@/stores/ui'
import { ClusterState } from '@bindings/biebie-kube/internal/domain'

const clusters = useClusterStore()
const ui = useUIStore()

const overview = ref<McpOverview | null>(null)
const catalog = ref<McpPermissionGroup[]>([])
const grants = ref<McpGrant[]>([])
const activity = ref<McpActivityEntry[]>([])
const loading = ref(true)
const expanded = ref<Record<string, boolean>>({ workloads: true })

const clientPreset = ref<McpClientPreset>(McpClientPreset.McpClientCursor)
const clientLabel = ref('Cursor')
const clusterId = ref('')
const selectedNs = ref<string[]>([])
const allNamespaces = ref(false)
const clusterScoped = ref(false)
const lifetimeMin = ref(30)
const dataAck = ref(false)
const productionAck = ref(false)
const selectedPerms = ref<Set<McpResourcePermissionID>>(
  new Set([McpResourcePermissionID.PermPods, McpResourcePermissionID.PermDeploy]),
)
const showCreate = ref(false)
const copyLine = ref('')

const presets = [
  McpClientPreset.McpClientCursor,
  McpClientPreset.McpClientClaudeCode,
  McpClientPreset.McpClientCodex,
  McpClientPreset.McpClientGrok,
  McpClientPreset.McpClientGemini,
  McpClientPreset.McpClientCustom,
]

const lifetimes = [15, 30, 60, 480]

const grantClusters = computed(() => clusters.clusters)

const activeCluster = computed(() => grantClusters.value.find((c) => c.id === clusterId.value))

const clusterSession = computed(() => (clusterId.value ? clusters.sessions[clusterId.value] : undefined))

const clusterIsConnected = computed(() => clusterSession.value?.state === ClusterState.ClusterConnected)

const clusterConnecting = computed(() => clusterSession.value?.state === ClusterState.ClusterConnecting)

function clusterSessionLabel(id: string): string {
  const s = clusters.sessions[id]?.state
  if (s === ClusterState.ClusterConnected) return 'connected'
  if (s === ClusterState.ClusterConnecting) return 'connecting'
  if (s === ClusterState.ClusterWaitingAccess) return 'waiting for access'
  return 'not connected'
}

const isProduction = computed(() => activeCluster.value?.environmentKind === 'production')

const nsOptions = ref<string[]>([])
/** Manual namespace entry when the cluster is not connected yet. */
const namespacesManual = ref('default')

const implementedPerms = computed(() => {
  const out: McpPermissionDefinition[] = []
  for (const g of catalog.value) {
    for (const p of g.permissions ?? []) {
      if (p.implemented) out.push(p)
    }
  }
  return out
})

watch(clientPreset, (p) => {
  if (p !== McpClientPreset.McpClientCustom) clientLabel.value = p
})

async function waitForClusterConnected(id: string, timeoutMs = 120_000) {
  const t0 = Date.now()
  while (Date.now() - t0 < timeoutMs) {
    const state = clusters.sessions[id]?.state
    if (state === ClusterState.ClusterConnected) return true
    if (state !== ClusterState.ClusterConnecting) return false
    await new Promise((r) => setTimeout(r, 250))
  }
  return clusters.sessions[id]?.state === ClusterState.ClusterConnected
}

async function ensureClusterConnected(id: string) {
  const state = clusters.sessions[id]?.state
  if (state === ClusterState.ClusterConnected) {
    return true
  }
  if (state === ClusterState.ClusterConnecting) {
    return waitForClusterConnected(id)
  }
  await clusters.connect(id)
  if (clusters.sessions[id]?.state === ClusterState.ClusterConnected) {
    return true
  }
  if (clusters.error) {
    ui.say(clusters.error, 'bad')
  }
  return waitForClusterConnected(id, 60_000)
}

watch(clusterId, async (id) => {
  if (!id) return
  await ensureClusterConnected(id)
  const cached = clusters.namespaces[id]
  if (cached?.length) {
    nsOptions.value = cached
  } else if (clusters.sessions[id]?.state === ClusterState.ClusterConnected) {
    nsOptions.value = await api.listNamespaces(id)
  } else {
    nsOptions.value = []
  }
  selectedNs.value = selectedNs.value.filter((n) => nsOptions.value.includes(n))
  if (!selectedNs.value.length && nsOptions.value.includes('default')) {
    selectedNs.value = ['default']
  }
})

onMounted(async () => {
  loading.value = true
  try {
    if (!clusters.clusters.length) {
      await clusters.load()
    }
    overview.value = await McpService.McpOverview()
    catalog.value = (await McpService.McpPermissionCatalog()) ?? []
    grants.value = (await McpService.ListMcpGrants()) ?? []
    activity.value = (await McpService.ListMcpActivity()) ?? []
    if (grantClusters.value[0]) clusterId.value = grantClusters.value[0].id
  } finally {
    loading.value = false
  }
})

async function refresh() {
  overview.value = await McpService.McpOverview()
  grants.value = (await McpService.ListMcpGrants()) ?? []
  activity.value = (await McpService.ListMcpActivity()) ?? []
}

async function toggleEnabled(on: boolean) {
  await McpService.SetMcpEnabled(on)
  await refresh()
  ui.say(on ? 'Agent Access enabled.' : 'Agent Access disabled.', 'ok')
}

function toggleGroup(key: string) {
  expanded.value[key] = !expanded.value[key]
}

function groupChecked(g: McpPermissionGroup) {
  const impl = (g.permissions ?? []).filter((p) => p.implemented)
  if (!impl.length) return false
  return impl.every((p) => selectedPerms.value.has(p.id))
}

function groupIndeterminate(g: McpPermissionGroup) {
  const impl = (g.permissions ?? []).filter((p) => p.implemented)
  const n = impl.filter((p) => selectedPerms.value.has(p.id)).length
  return n > 0 && n < impl.length
}

function toggleGroupSelection(g: McpPermissionGroup, on: boolean) {
  for (const p of g.permissions ?? []) {
    if (!p.implemented) continue
    if (on) selectedPerms.value.add(p.id)
    else selectedPerms.value.delete(p.id)
  }
}

function togglePerm(id: McpResourcePermissionID) {
  if (selectedPerms.value.has(id)) selectedPerms.value.delete(id)
  else selectedPerms.value.add(id)
}

function formatLifetime(sec?: number) {
  if (sec == null || sec <= 0) return 'expired'
  if (sec < 3600) return `${Math.ceil(sec / 60)}m left`
  return `${Math.floor(sec / 3600)}h ${Math.ceil((sec % 3600) / 60)}m left`
}

const effectiveSummary = computed(() => {
  const perms = [...selectedPerms.value]
  const ns = allNamespaces.value ? 'all namespaces (opt-in)' : selectedNs.value.join(', ') || '—'
  return { mode: 'Observe only', namespaces: ns, permissions: perms.length, clusterScoped: clusterScoped.value }
})

async function createGrant() {
  if (!dataAck.value) {
    ui.say('Acknowledge data sharing before creating a grant.', 'bad')
    return
  }
  if (isProduction.value && !productionAck.value) {
    ui.say('Production cluster requires extra confirmation.', 'bad')
    return
  }
  if (!clusterId.value || selectedPerms.value.size === 0) {
    ui.say('Select cluster and at least one permission.', 'bad')
    return
  }
  let grantNamespaces = selectedNs.value
  if (!allNamespaces.value) {
    if (!grantNamespaces.length && nsOptions.value.length === 0) {
      grantNamespaces = namespacesManual.value
        .split(/[\s,]+/)
        .map((s) => s.trim())
        .filter(Boolean)
    }
    if (grantNamespaces.length === 0) {
      ui.say('Select or type at least one namespace.', 'bad')
      return
    }
  }
  if (!clusterIsConnected.value) {
    const ok = await ensureClusterConnected(clusterId.value)
    if (!ok) {
      ui.say('This cluster must be connected before creating a grant.', 'bad')
      return
    }
  }
  const caps: McpCapability[] = []
  if (clusterScoped.value) caps.push(McpCapability.McpCapClusterScopedInventory)
  if (allNamespaces.value) caps.push(McpCapability.McpCapAllNamespaces)

  const input: McpGrantInput = {
    clientLabel: clientLabel.value.trim() || 'MCP client',
    clientPreset: clientPreset.value,
    clusterId: clusterId.value,
    namespaces: allNamespaces.value ? [] : [...grantNamespaces],
    allNamespaces: allNamespaces.value,
    tools: [
      McpTool.McpToolListSharedClusters,
      McpTool.McpToolListResources,
      McpTool.McpToolGetResourceSummary,
      McpTool.McpToolExplainResource,
    ],
    permissions: [...selectedPerms.value] as McpResourcePermissionID[],
    capabilities: caps,
    accessMode: McpAccessMode.McpAccessObserve,
    lifetimeMin: lifetimeMin.value,
    dataSharingAck: true,
    productionAck: productionAck.value,
  }
  try {
    const g = await McpService.CreateMcpGrant(input)
    await refresh()
    showCreate.value = false
    ui.say(`Access grant created for ${g.clientLabel}.`, 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function revoke(id: string) {
  if (!McpService.RevokeMcpGrant(id)) {
    ui.say('Grant already ended.', 'bad')
    return
  }
  await refresh()
}

async function revokeAll() {
  if (!window.confirm('Revoke every active Agent Access grant?')) return
  McpService.RevokeAllMcpGrants()
  await refresh()
  ui.say('All grants revoked.', 'ok')
}

async function copyClientConfig(id: string) {
  try {
    const cfg = await McpService.McpClientConfig(id)
    copyLine.value = cfg.cursorJson
    await navigator.clipboard.writeText(cfg.cursorJson)
    ui.say('Cursor mcp.json snippet copied.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}

async function copyGrantId(id: string) {
  try {
    await navigator.clipboard.writeText(id)
    ui.say('MCP grant ID copied.', 'ok')
  } catch (err) {
    ui.say(message(err), 'bad')
  }
}
</script>

<template>
  <section class="space-y-6 text-sm">
    <header class="space-y-1">
      <h2 class="text-base font-semibold text-ink">Agent Access</h2>
      <p class="max-w-2xl text-xs leading-relaxed text-ink-muted">
        Local read-only MCP for AI clients. Biebie Kube enforces grants; helpers never hold cluster credentials.
        Assisted operations are observe-only in this release.
      </p>
    </header>

    <div v-if="overview" class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
      <div class="rounded-lg border border-line bg-surface-2/70 px-3 py-2.5">
        <p class="text-[10px] font-semibold uppercase tracking-wider text-ink-faint">MCP server</p>
        <p class="mt-1 font-medium" :class="overview.enabled ? 'text-ok' : 'text-ink-muted'">
          {{ overview.enabled ? 'Enabled' : 'Disabled' }}
        </p>
        <label class="mt-2 flex items-center gap-2 text-xs">
          <input
            type="checkbox"
            class="accent-[var(--color-brand)]"
            :checked="overview.enabled"
            @change="toggleEnabled(($event.target as HTMLInputElement).checked)"
          />
          Allow new grants
        </label>
      </div>
      <div class="rounded-lg border border-line bg-surface-2/70 px-3 py-2.5">
        <p class="text-[10px] font-semibold uppercase tracking-wider text-ink-faint">Transport</p>
        <p class="mt-1 text-xs text-ink">{{ overview.transport }}</p>
        <p v-if="overview.bridgeAddress" class="mt-1 truncate font-mono text-[10px] text-ink-faint">{{ overview.bridgeAddress }}</p>
      </div>
      <div class="rounded-lg border border-line bg-surface-2/70 px-3 py-2.5">
        <p class="text-[10px] font-semibold uppercase tracking-wider text-ink-faint">Helper</p>
        <p class="mt-1" :class="overview.helperAvailable ? 'text-ok' : 'text-bad'">
          {{ overview.helperAvailable ? 'Available' : 'Not found' }}
        </p>
        <p v-if="overview.helperPath" class="mt-1 truncate font-mono text-[10px] text-ink-faint">{{ overview.helperPath }}</p>
      </div>
      <div class="rounded-lg border border-line bg-surface-2/70 px-3 py-2.5">
        <p class="text-[10px] font-semibold uppercase tracking-wider text-ink-faint">Active grants</p>
        <p class="mt-1 text-lg font-semibold text-ink">{{ overview.activeGrantCount }}</p>
        <p class="mt-1 text-[10px] text-ink-faint">{{ activity.length }} recent events</p>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <button
        type="button"
        class="rounded-lg bg-brand px-3 py-1.5 text-xs font-semibold text-surface-1 hover:bg-brand-strong"
        :disabled="!overview?.enabled"
        @click="showCreate = !showCreate"
      >
        {{ showCreate ? 'Hide grant form' : 'Create access grant' }}
      </button>
      <button
        v-if="grants.length"
        type="button"
        class="rounded-lg border border-line px-3 py-1.5 text-xs text-bad hover:border-bad/50"
        @click="revokeAll"
      >
        Revoke all
      </button>
    </div>

    <div v-if="showCreate && overview?.enabled" class="rounded-xl border border-line bg-surface-2/50 p-4 space-y-4">
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="block text-xs">
          <span class="font-semibold text-ink-faint">AI client</span>
          <select v-model="clientPreset" class="mt-1 w-full rounded-lg border border-line bg-surface-2 px-2 py-1.5 text-ink">
            <option v-for="p in presets" :key="p" :value="p">{{ p }}</option>
          </select>
        </label>
        <label class="block text-xs">
          <span class="font-semibold text-ink-faint">Label</span>
          <input v-model="clientLabel" class="mt-1 w-full rounded-lg border border-line bg-surface-2 px-2 py-1.5 text-ink" />
        </label>
        <label class="block text-xs sm:col-span-2">
          <span class="font-semibold text-ink-faint">Cluster</span>
          <select v-model="clusterId" class="mt-1 w-full rounded-lg border border-line bg-surface-2 px-2 py-1.5 text-ink">
            <option v-for="c in grantClusters" :key="c.id" :value="c.id">
              {{ c.name }} · {{ c.environmentKind }} · {{ clusterSessionLabel(c.id) }}
            </option>
          </select>
          <p v-if="clusterId && clusterConnecting" class="mt-1 text-[10px] text-info">Connecting…</p>
          <p v-else-if="clusterId && !clusterIsConnected" class="mt-1 text-[10px] text-warn">
            Not connected — finish access/VPN if prompted, or pick another cluster.
          </p>
        </label>
        <label class="block text-xs sm:col-span-2">
          <span class="font-semibold text-ink-faint">Namespaces</span>
          <input
            v-if="!allNamespaces && nsOptions.length === 0"
            v-model="namespacesManual"
            class="mt-1 w-full rounded-lg border border-line bg-surface-2 px-2 py-1.5 font-mono text-xs text-ink"
            placeholder="default, kube-system"
          />
          <div v-else-if="!allNamespaces" class="mt-1 flex flex-wrap gap-1.5">
            <button
              v-for="ns in nsOptions"
              :key="ns"
              type="button"
              class="rounded-full border px-2 py-0.5 text-[11px]"
              :class="selectedNs.includes(ns) ? 'border-brand bg-brand/15 text-ink' : 'border-line text-ink-muted'"
              @click="selectedNs.includes(ns) ? (selectedNs = selectedNs.filter((x) => x !== ns)) : selectedNs.push(ns)"
            >
              {{ ns }}
            </button>
          </div>
          <p v-else class="mt-1 text-ink-muted">All namespaces (explicit opt-in)</p>
        </label>
        <label class="flex items-center gap-2 text-xs sm:col-span-2">
          <input v-model="allNamespaces" type="checkbox" class="accent-[var(--color-brand)]" />
          All namespaces (requires separate opt-in)
        </label>
        <label class="block text-xs">
          <span class="font-semibold text-ink-faint">Expiration</span>
          <select v-model.number="lifetimeMin" class="mt-1 w-full rounded-lg border border-line bg-surface-2 px-2 py-1.5">
            <option v-for="m in lifetimes" :key="m" :value="m">{{ m }} minutes</option>
          </select>
        </label>
        <label class="flex items-center gap-2 text-xs">
          <input v-model="clusterScoped" type="checkbox" class="accent-[var(--color-brand)]" />
          Cluster-scoped inventory (nodes, cluster-wide reads)
        </label>
      </div>

      <div class="space-y-2">
        <p class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">Resource permissions</p>
        <div v-for="g in catalog" :key="g.key" class="rounded-lg border border-line/70">
          <button
            type="button"
            class="flex w-full items-center gap-2 px-3 py-2 text-left text-xs font-medium text-ink"
            @click="toggleGroup(g.key)"
          >
            <input
              type="checkbox"
              class="accent-[var(--color-brand)]"
              :checked="groupChecked(g)"
              :indeterminate="groupIndeterminate(g)"
              @click.stop
              @change="toggleGroupSelection(g, ($event.target as HTMLInputElement).checked)"
            />
            {{ g.title }}
            <span class="ml-auto text-ink-faint">{{ expanded[g.key] ? '▾' : '▸' }}</span>
          </button>
          <ul v-show="expanded[g.key]" class="border-t border-line/60 px-3 py-2 space-y-1">
            <li v-for="p in g.permissions" :key="p.id" class="flex items-start gap-2 text-xs">
              <input
                type="checkbox"
                class="mt-0.5 accent-[var(--color-brand)]"
                :disabled="!p.implemented"
                :checked="selectedPerms.has(p.id)"
                @change="togglePerm(p.id)"
              />
              <span :class="p.implemented ? 'text-ink' : 'text-ink-faint line-through'">
                {{ p.title }}
                <span v-if="!p.implemented" class="text-[10px]"> (planned)</span>
              </span>
            </li>
          </ul>
        </div>
      </div>

      <div class="rounded-lg bg-surface-3 px-3 py-2 text-xs text-ink-muted">
        <strong class="text-ink">Effective access:</strong> {{ effectiveSummary.mode }} · {{ effectiveSummary.namespaces }} ·
        {{ effectiveSummary.permissions }} permission(s)
        <span v-if="effectiveSummary.clusterScoped"> · cluster-scoped opt-in</span>
      </div>

      <label class="flex items-start gap-2 text-xs">
        <input v-model="dataAck" type="checkbox" class="mt-0.5 accent-[var(--color-brand)]" />
        Names in granted namespaces may leave this computer for my MCP client and its provider.
      </label>
      <label v-if="isProduction" class="flex items-start gap-2 text-xs">
        <input v-model="productionAck" type="checkbox" class="mt-0.5 accent-[var(--color-brand)]" />
        I understand this is a production cluster.
      </label>

      <button type="button" class="rounded-lg bg-brand px-3 py-1.5 text-xs font-semibold text-surface-1" @click="createGrant">
        Create grant
      </button>
    </div>

    <div v-if="grants.length" class="space-y-2">
      <h3 class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">Active grants</h3>
      <article
        v-for="g in grants"
        :key="g.id"
        class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-line bg-surface-2/40 px-3 py-2.5"
      >
        <div class="min-w-0">
          <p class="font-medium text-ink">{{ g.clientLabel }}</p>
          <p class="text-xs text-ink-muted">
            {{ g.clusterName }} · {{ g.environment }} ·
            {{ g.allNamespaces ? 'all namespaces' : g.namespaces?.join(', ') }}
          </p>
          <p class="mt-0.5 text-[10px] text-ink-faint">
            {{ g.accessMode || 'observe' }} · {{ g.permissions?.length ?? 0 }} resources · {{ formatLifetime(g.remainingLifetimeS) }}
          </p>
          <p class="mt-1 flex flex-wrap items-center gap-1.5 text-[10px] text-ink-faint">
            <span class="shrink-0 font-semibold uppercase tracking-wide">MCP grant</span>
            <code
              class="max-w-full truncate rounded border border-line/70 bg-surface-3/80 px-1.5 py-0.5 font-mono text-[10px] text-ink"
              :title="g.id"
            >
              {{ g.id }}
            </code>
            <button
              type="button"
              class="shrink-0 rounded border border-line/70 px-1.5 py-0.5 text-[10px] hover:border-brand/40"
              @click="copyGrantId(g.id)"
            >
              Copy ID
            </button>
          </p>
        </div>
        <div class="flex shrink-0 gap-1.5">
          <button type="button" class="rounded border border-line px-2 py-1 text-[10px] hover:border-brand/40" @click="copyClientConfig(g.id)">
            Copy client config
          </button>
          <button type="button" class="rounded border border-line px-2 py-1 text-[10px] text-bad" @click="revoke(g.id)">Revoke</button>
        </div>
      </article>
    </div>
    <p v-else-if="!loading" class="text-xs text-ink-muted">No active grants.</p>

    <div v-if="activity.length" class="space-y-2">
      <h3 class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">Recent activity</h3>
      <div class="max-h-48 overflow-auto rounded-lg border border-line">
        <table class="w-full text-left text-[11px]">
          <thead class="sticky top-0 bg-surface-2 text-ink-faint">
            <tr>
              <th class="px-2 py-1">Time</th>
              <th class="px-2 py-1">Client</th>
              <th class="px-2 py-1">Tool</th>
              <th class="px-2 py-1">Outcome</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(a, i) in [...activity].reverse().slice(0, 20)" :key="i" class="border-t border-line/50">
              <td class="px-2 py-1 font-mono">{{ new Date(a.at).toLocaleTimeString() }}</td>
              <td class="px-2 py-1">{{ a.clientLabel || '—' }}</td>
              <td class="px-2 py-1">{{ a.tool }}</td>
              <td class="px-2 py-1" :class="a.outcome === 'ok' ? 'text-ok' : 'text-bad'">{{ a.outcome }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </section>
</template>