<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { McpService } from '@bindings/biebie-kube'
import {
  ClusterState,
  McpAccessMode,
  McpCapability,
  McpClientPreset,
  McpRemoteTransportState,
  McpResourcePermissionID,
  McpTool,
  type McpGrant,
  type McpGrantInput,
  type McpOverview,
  type McpPermissionGroup,
  type McpRemotePublicationCreated,
  type McpRemoteSettings,
  type McpRemoteTransportOverview,
} from '@bindings/biebie-kube/internal/domain'
import EnvironmentBadge from '@/components/common/EnvironmentBadge.vue'
import StateDot from '@/components/common/StateDot.vue'
import { api, copyToClipboard, message } from '@/api'
import { useClusterStore } from '@/stores/clusters'
import { useUIStore } from '@/stores/ui'
import { EnvironmentKind } from '@/types'
import AgentIcon from './AgentIcon.vue'
import {
  AGENT_PRESETS,
  GRANT_DURATION_OPTIONS,
  PERMISSION_PRESETS,
  REMOTE_BEARER_DURATION_OPTIONS,
  permissionTitleMap,
  type AgentPresetOption,
  type PermissionPreset,
} from './agentAccessModel'

const props = defineProps<{
  open: boolean
  catalog: McpPermissionGroup[]
  overview: McpOverview | null
  remoteOverview: McpRemoteTransportOverview | null
  remoteSettings: McpRemoteSettings
}>()

const emit = defineEmits<{
  close: []
  created: []
}>()

const clusters = useClusterStore()
const ui = useUIStore()

type Step = 1 | 2 | 3 | 4 | 'done'

const step = ref<Step>(1)
const submitting = ref(false)
const stepError = ref('')

// Step 1 — Agent & Transport
const selectedPreset = ref<McpClientPreset>(McpClientPreset.McpClientCursor)
const displayName = ref('Cursor')
const transportKind = ref<'local' | 'remote'>('local')

// Step 2 — Scope
const clusterId = ref('')
const nsQuery = ref('')
const nsOptions = ref<string[]>([])
const loadingNs = ref(false)
const selectedNs = ref<string[]>([])
const manualNsInput = ref('')
const allNamespaces = ref(false)

// Step 3 — Permissions
const selectedPerms = ref<Set<McpResourcePermissionID>>(
  new Set([McpResourcePermissionID.PermPods, McpResourcePermissionID.PermDeploy]),
)
const clusterScopedAck = ref(false)
const expandedGroups = ref<Record<string, boolean>>({ workloads: true })
const previewPreset = ref<PermissionPreset | null>(null)

// Step 4 — Review & Duration
const grantDurationMin = ref(60)
const remoteDurationMin = ref(240)
const enableListenerIfOff = ref(true)
const privacyAck = ref(false)
const productionAck = ref(false)

// Completion result (shown once, plaintext bearer never persisted)
const completedGrant = ref<McpGrant | null>(null)
const completedLocalJson = ref('')
const completedRemote = ref<McpRemotePublicationCreated | null>(null)

const activePresetOption = computed<AgentPresetOption>(
  () => AGENT_PRESETS.find((p) => p.id === selectedPreset.value) ?? AGENT_PRESETS[0]!,
)

const availableClusters = computed(() => clusters.clusters)
const selectedCluster = computed(() => availableClusters.value.find((c) => c.id === clusterId.value))
const clusterSession = computed(() => (clusterId.value ? clusters.sessions[clusterId.value] : undefined))
const clusterConnected = computed(() => clusterSession.value?.state === ClusterState.ClusterConnected)
const clusterConnecting = computed(() => clusterSession.value?.state === ClusterState.ClusterConnecting)
const isProduction = computed(
  () => selectedCluster.value?.environmentKind === EnvironmentKind.EnvironmentProduction,
)

const filteredNsOptions = computed(() => {
  const q = nsQuery.value.trim().toLowerCase()
  if (!q) return nsOptions.value
  return nsOptions.value.filter((ns) => ns.toLowerCase().includes(q))
})

const grantableGroups = computed(() =>
  props.catalog
    .map((g) => ({
      ...g,
      permissions: (g.permissions ?? []).filter((p) => p.implemented),
    }))
    .filter((g) => g.permissions.length > 0),
)

const permById = computed(() => permissionTitleMap(grantableGroups.value))

const hasClusterScopedSelection = computed(() => {
  for (const id of selectedPerms.value) {
    if (permById.value.get(id)?.clusterScoped) return true
  }
  return false
})

const selectedPermTitles = computed(() =>
  [...selectedPerms.value].map((id) => permById.value.get(id)?.title ?? id),
)

const remoteListenerActive = computed(
  () => props.remoteOverview?.state === McpRemoteTransportState.McpRemoteListening,
)

const effectiveRemoteEndpoint = computed(() => {
  if (props.remoteOverview?.publicEndpoint) return props.remoteOverview.publicEndpoint
  return props.remoteOverview?.localEndpoint || 'http://127.0.0.1:17890/mcp'
})

const effectiveDurationSummary = computed(() => {
  const grantOpt = GRANT_DURATION_OPTIONS.find((o) => o.minutes === grantDurationMin.value)
  const grantLabel = grantOpt?.label ?? `${grantDurationMin.value} minutes`
  if (transportKind.value === 'local') return grantLabel
  const effectiveMin = Math.min(grantDurationMin.value, remoteDurationMin.value)
  const remOpt = GRANT_DURATION_OPTIONS.find((o) => o.minutes === effectiveMin) ??
    REMOTE_BEARER_DURATION_OPTIONS.find((o) => o.minutes === effectiveMin)
  return remOpt
    ? `${remOpt.label} (capped by underlying ${grantLabel} grant)`
    : `${effectiveMin} minutes`
})

function resetWizard() {
  step.value = 1
  stepError.value = ''
  submitting.value = false
  selectedPreset.value = McpClientPreset.McpClientCursor
  displayName.value = 'Cursor'
  transportKind.value = 'local'
  clusterId.value = availableClusters.value[0]?.id ?? ''
  nsQuery.value = ''
  selectedNs.value = []
  manualNsInput.value = ''
  allNamespaces.value = false
  selectedPerms.value = new Set([McpResourcePermissionID.PermPods, McpResourcePermissionID.PermDeploy])
  clusterScopedAck.value = false
  expandedGroups.value = { workloads: true }
  previewPreset.value = null
  grantDurationMin.value = 60
  remoteDurationMin.value = 240
  enableListenerIfOff.value = true
  privacyAck.value = false
  productionAck.value = false
  completedGrant.value = null
  completedLocalJson.value = ''
  completedRemote.value = null
}

watch(
  () => props.open,
  async (open) => {
    if (!open) {
      // Scrub one-time secret immediately on close
      completedRemote.value = null
      return
    }
    resetWizard()
    if (clusterId.value) {
      await loadNamespacesForCluster(clusterId.value)
    }
  },
)

function choosePreset(preset: AgentPresetOption) {
  selectedPreset.value = preset.id
  displayName.value = preset.defaultLabel
  transportKind.value = preset.defaultTransport
}

async function waitForClusterConnected(id: string, timeoutMs = 45_000): Promise<boolean> {
  const t0 = Date.now()
  while (Date.now() - t0 < timeoutMs) {
    const state = clusters.sessions[id]?.state
    if (state === ClusterState.ClusterConnected) return true
    if (state !== ClusterState.ClusterConnecting) return false
    await new Promise((r) => setTimeout(r, 250))
  }
  return clusters.sessions[id]?.state === ClusterState.ClusterConnected
}

async function ensureConnected(id: string): Promise<boolean> {
  const state = clusters.sessions[id]?.state
  if (state === ClusterState.ClusterConnected) return true
  if (state === ClusterState.ClusterConnecting) return waitForClusterConnected(id)
  await clusters.connect(id)
  if (clusters.sessions[id]?.state === ClusterState.ClusterConnected) return true
  return waitForClusterConnected(id, 30_000)
}

async function loadNamespacesForCluster(id: string) {
  if (!id) return
  loadingNs.value = true
  try {
    const cached = clusters.namespaces[id]
    if (cached?.length) {
      nsOptions.value = cached
    } else if (clusters.sessions[id]?.state === ClusterState.ClusterConnected) {
      nsOptions.value = await api.listNamespaces(id)
    } else {
      nsOptions.value = []
    }
    selectedNs.value = selectedNs.value.filter((n) => nsOptions.value.includes(n))
    if (selectedNs.value.length === 0 && nsOptions.value.includes('default')) {
      selectedNs.value = ['default']
    }
  } finally {
    loadingNs.value = false
  }
}

watch(clusterId, async (id) => {
  productionAck.value = false
  if (!id || !props.open) return
  await loadNamespacesForCluster(id)
})

async function connectClusterNow() {
  if (!clusterId.value) return
  loadingNs.value = true
  stepError.value = ''
  try {
    const ok = await ensureConnected(clusterId.value)
    if (ok) {
      nsOptions.value = await api.listNamespaces(clusterId.value)
      if (selectedNs.value.length === 0 && nsOptions.value.includes('default')) {
        selectedNs.value = ['default']
      }
    } else {
      stepError.value = clusters.error || 'Cluster could not connect. Verify VPN/Tobiro or kubeconfig.'
    }
  } finally {
    loadingNs.value = false
  }
}

function addManualNamespace() {
  const tokens = manualNsInput.value
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean)
  for (const t of tokens) {
    if (!selectedNs.value.includes(t)) {
      selectedNs.value.push(t)
    }
  }
  manualNsInput.value = ''
}

function toggleNamespace(ns: string) {
  if (selectedNs.value.includes(ns)) {
    selectedNs.value = selectedNs.value.filter((x) => x !== ns)
  } else {
    selectedNs.value.push(ns)
  }
}

function groupSelectedCount(g: McpPermissionGroup): number {
  return (g.permissions ?? []).filter((p) => selectedPerms.value.has(p.id)).length
}

function groupChecked(g: McpPermissionGroup): boolean {
  const perms = g.permissions ?? []
  return perms.length > 0 && perms.every((p) => selectedPerms.value.has(p.id))
}

function groupIndeterminate(g: McpPermissionGroup): boolean {
  const perms = g.permissions ?? []
  const n = groupSelectedCount(g)
  return n > 0 && n < perms.length
}

function toggleGroupSelection(g: McpPermissionGroup, checked: boolean) {
  const next = new Set(selectedPerms.value)
  for (const p of g.permissions ?? []) {
    if (checked) next.add(p.id)
    else next.delete(p.id)
  }
  selectedPerms.value = next
}

function togglePermission(id: McpResourcePermissionID) {
  const next = new Set(selectedPerms.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  selectedPerms.value = next
}

function applyPermissionPreset(preset: PermissionPreset) {
  const validIds = new Set<McpResourcePermissionID>()
  for (const id of preset.permissions) {
    if (permById.value.has(id)) validIds.add(id)
  }
  selectedPerms.value = validIds
  if (preset.requiresClusterScoped) {
    clusterScopedAck.value = true
  } else {
    clusterScopedAck.value = false
  }
  previewPreset.value = preset
}

function nextStep() {
  stepError.value = ''
  if (step.value === 1) {
    if (!displayName.value.trim()) {
      stepError.value = 'Provide a display name for this agent.'
      return
    }
    if (transportKind.value === 'local' && props.overview && !props.overview.helperAvailable) {
      stepError.value =
        props.overview.helperProblem ||
        'Local MCP helper binary is unavailable. Switch to Remote HTTP or check Connections.'
      return
    }
    step.value = 2
    return
  }

  if (step.value === 2) {
    if (!clusterId.value) {
      stepError.value = 'Choose a Kubernetes cluster.'
      return
    }
    if (!allNamespaces.value) {
      if (manualNsInput.value.trim()) addManualNamespace()
      if (selectedNs.value.length === 0) {
        stepError.value = 'Select or enter at least one namespace, or opt in to All namespaces.'
        return
      }
    }
    if (isProduction.value && !productionAck.value) {
      stepError.value = 'Confirm that you intend to share data from a production cluster.'
      return
    }
    step.value = 3
    return
  }

  if (step.value === 3) {
    if (selectedPerms.value.size === 0) {
      stepError.value = 'Select at least one read-only resource permission.'
      return
    }
    if (hasClusterScopedSelection.value && !clusterScopedAck.value) {
      stepError.value = 'Cluster-scoped permissions (such as Nodes) require explicit acknowledgement.'
      return
    }
    step.value = 4
  }
}

function prevStep() {
  stepError.value = ''
  if (step.value === 4) step.value = 3
  else if (step.value === 3) step.value = 2
  else if (step.value === 2) step.value = 1
}

async function completeAuthorize() {
  stepError.value = ''
  if (!privacyAck.value) {
    stepError.value = 'Acknowledge data sharing before authorizing this agent.'
    return
  }
  if (isProduction.value && !productionAck.value) {
    stepError.value = 'Production cluster confirmation is required.'
    return
  }

  submitting.value = true
  let newlyCreatedGrantId: string | null = null

  try {
    // 1. Ensure cluster is connected so a live sessionEpoch exists
    const connected = await ensureConnected(clusterId.value)
    if (!connected) {
      stepError.value = 'Cluster must be connected before issuing an access grant.'
      return
    }

    // 2. If Remote HTTP requested and listener is off + user opted to enable, turn listener on first
    if (transportKind.value === 'remote' && !props.remoteSettings.httpEnabled && enableListenerIfOff.value) {
      await McpService.SetMcpRemoteSettings({
        ...props.remoteSettings,
        httpEnabled: true,
      })
    }

    // 3. Build capabilities
    const caps: McpCapability[] = []
    if (allNamespaces.value) caps.push(McpCapability.McpCapAllNamespaces)
    if (hasClusterScopedSelection.value && clusterScopedAck.value) {
      caps.push(McpCapability.McpCapClusterScopedInventory)
    }

    const input: McpGrantInput = {
      clientLabel: displayName.value.trim(),
      clientPreset: selectedPreset.value,
      clusterId: clusterId.value,
      namespaces: allNamespaces.value ? [] : [...selectedNs.value],
      allNamespaces: allNamespaces.value,
      tools: [
        McpTool.McpToolListSharedClusters,
        McpTool.McpToolListResources,
        McpTool.McpToolGetResourceSummary,
        McpTool.McpToolExplainResource,
      ],
      permissions: [...selectedPerms.value],
      capabilities: caps,
      accessMode: McpAccessMode.McpAccessObserve,
      lifetimeMin: grantDurationMin.value,
      dataSharingAck: true,
      productionAck: productionAck.value,
    }

    // 4. Create underlying grant
    const createdGrant = await McpService.CreateMcpGrant(input)
    newlyCreatedGrantId = createdGrant.id

    if (transportKind.value === 'local') {
      const cfg = await McpService.McpClientConfig(createdGrant.id)
      completedGrant.value = createdGrant
      completedLocalJson.value = cfg.cursorJson
      step.value = 'done'
      emit('created')
      return
    }

    // 5. Remote: mint transport-bound bearer; on failure safely roll back ONLY newlyCreatedGrantId
    const effectiveRemoteMin = Math.min(grantDurationMin.value, remoteDurationMin.value)
    try {
      const remoteCreated = await McpService.EnableMcpRemotePublication({
        grantId: createdGrant.id,
        lifetimeMin: effectiveRemoteMin,
      })
      completedGrant.value = createdGrant
      completedRemote.value = remoteCreated
      step.value = 'done'
      emit('created')
    } catch (remoteErr) {
      // Safe rollback: revoke only the grant just created in this transaction; never touch unrelated grants
      if (newlyCreatedGrantId) {
        await McpService.RevokeMcpGrant(newlyCreatedGrantId)
      }
      throw remoteErr
    }
  } catch (err) {
    stepError.value = message(err)
  } finally {
    submitting.value = false
  }
}

async function copySnippet(label: string, text: string) {
  if (!text || !(await copyToClipboard(text))) {
    ui.say('Could not copy to clipboard.', 'bad')
    return
  }
  ui.say(`${label} copied.`, 'ok')
}

function envKind(raw?: string): EnvironmentKind {
  if (raw === EnvironmentKind.EnvironmentProduction) return EnvironmentKind.EnvironmentProduction
  if (raw === EnvironmentKind.EnvironmentStaging) return EnvironmentKind.EnvironmentStaging
  if (raw === EnvironmentKind.EnvironmentDevelopment) return EnvironmentKind.EnvironmentDevelopment
  return EnvironmentKind.EnvironmentUnknown
}
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-[70] flex items-center justify-center bg-black/60 p-4"
    @click.self="step === 'done' ? emit('close') : undefined"
  >
    <div
      class="flex max-h-[88vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-line bg-surface-1 shadow-2xl"
      role="dialog"
      aria-label="Connect AI Agent"
    >
      <!-- Dialog Header & Step Indicator -->
      <header class="border-b border-line bg-surface-2 px-5 py-3.5">
        <div class="flex items-center justify-between">
          <div>
            <h2 class="text-sm font-semibold text-ink">
              {{ step === 'done' ? `${displayName} authorized` : 'Connect AI Agent' }}
            </h2>
            <p class="mt-0.5 text-xs text-ink-muted">
              {{
                step === 'done'
                  ? 'Configure your AI client using the credentials below.'
                  : 'Scoped read-only Kubernetes intelligence — kubeconfigs never leave Biebie Kube.'
              }}
            </p>
          </div>
          <button
            type="button"
            class="rounded-lg border border-line px-2.5 py-1 text-xs text-ink-muted hover:text-ink"
            @click="emit('close')"
          >
            {{ step === 'done' ? 'Done' : 'Cancel' }}
          </button>
        </div>

        <!-- 4-step progress bar -->
        <ol v-if="step !== 'done'" class="mt-3 grid grid-cols-4 gap-2 text-[11px]">
          <li
            v-for="(label, idx) in ['1. Agent', '2. Scope', '3. Permissions', '4. Review']"
            :key="label"
            class="rounded-md border px-2.5 py-1 font-medium"
            :class="
              step === idx + 1
                ? 'border-brand/70 bg-brand/15 text-brand'
                : (step as number) > idx + 1
                  ? 'border-line-strong bg-surface-3 text-ink'
                  : 'border-line bg-surface-2/50 text-ink-faint'
            "
          >
            {{ label }}
          </li>
        </ol>
      </header>

      <!-- Body -->
      <div class="flex-1 overflow-y-auto px-5 py-4 text-xs space-y-4">
        <div
          v-if="stepError"
          class="rounded-xl border border-bad/40 bg-bad/15 px-3.5 py-2.5 text-xs text-ink"
          role="alert"
        >
          {{ stepError }}
        </div>

        <!-- STEP 1: AGENT & TRANSPORT -->
        <div v-if="step === 1" class="space-y-4">
          <div>
            <label class="block text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
              Choose an agent preset
            </label>
            <p class="mt-0.5 text-[11px] text-ink-muted">
              Presets fill sensible defaults; they do not bypass authorization or claim vendor certification.
            </p>
            <div class="mt-2.5 grid gap-2 sm:grid-cols-3">
              <button
                v-for="preset in AGENT_PRESETS"
                :key="preset.id"
                type="button"
                class="flex items-start gap-2.5 rounded-xl border p-2.5 text-left transition-colors"
                :class="
                  selectedPreset === preset.id
                    ? 'border-brand bg-brand/10 text-ink'
                    : 'border-line bg-surface-2/60 text-ink-muted hover:border-line-strong hover:text-ink'
                "
                @click="choosePreset(preset)"
              >
                <AgentIcon :kind="preset.icon" size="sm" />
                <div class="min-w-0">
                  <p class="font-semibold text-ink">{{ preset.title }}</p>
                  <p class="mt-0.5 text-[10px] leading-snug text-ink-muted">{{ preset.hint }}</p>
                </div>
              </button>
            </div>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <label class="block">
              <span class="text-[11px] font-semibold text-ink-muted">Display name</span>
              <input
                v-model="displayName"
                class="mt-1 w-full rounded-lg border border-line bg-surface-2 px-3 py-1.5 text-xs text-ink outline-none focus:border-brand"
                placeholder="e.g. Cursor — Staging Triage"
              />
            </label>

            <div>
              <span class="block text-[11px] font-semibold text-ink-muted">Connection type</span>
              <div class="mt-1 grid grid-cols-2 gap-1.5">
                <button
                  type="button"
                  class="rounded-lg border px-2.5 py-1.5 text-left transition-colors"
                  :class="
                    transportKind === 'local'
                      ? 'border-brand bg-brand/15 text-ink font-semibold'
                      : 'border-line bg-surface-2 text-ink-muted hover:text-ink'
                  "
                  @click="transportKind = 'local'"
                >
                  Local stdio
                </button>
                <button
                  type="button"
                  class="rounded-lg border px-2.5 py-1.5 text-left transition-colors"
                  :class="
                    transportKind === 'remote'
                      ? 'border-brand bg-brand/15 text-ink font-semibold'
                      : 'border-line bg-surface-2 text-ink-muted hover:text-ink'
                  "
                  @click="transportKind = 'remote'"
                >
                  Remote HTTP
                </button>
              </div>
            </div>
          </div>

          <div class="rounded-xl border border-line bg-surface-2/60 px-3.5 py-2.5 text-[11px] text-ink-muted">
            <template v-if="transportKind === 'local'">
              <strong class="text-ink">Local stdio:</strong> Runs <code class="font-mono text-ink">biebie-kube-mcp</code> on this computer and authenticates over a local OS socket.
            </template>
            <template v-else>
              <strong class="text-ink">Remote Streamable HTTP:</strong> Issues a hashed <code class="font-mono text-ink">rmcp_…</code> bearer for Biebie Kube's loopback listener (<code class="font-mono text-ink">127.0.0.1:{{ remoteSettings.listenPort || 17890 }}/mcp</code>) exposed via your own HTTPS tunnel.
            </template>
          </div>
        </div>

        <!-- STEP 2: SCOPE -->
        <div v-else-if="step === 2" class="space-y-4">
          <div>
            <label class="block text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
              Kubernetes cluster
            </label>
            <select
              v-model="clusterId"
              class="mt-1.5 w-full rounded-lg border border-line bg-surface-2 px-3 py-2 text-xs text-ink outline-none focus:border-brand"
            >
              <option v-for="c in availableClusters" :key="c.id" :value="c.id">
                {{ c.customerName ? `${c.customerName} / ` : '' }}{{ c.name }} ({{ c.environmentKind || 'unclassified' }})
              </option>
            </select>

            <div v-if="selectedCluster" class="mt-2 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-line bg-surface-2/60 px-3 py-2">
              <div class="flex items-center gap-2">
                <StateDot :state="clusterSession?.state" :pulse="clusterConnecting" />
                <span class="font-medium text-ink">{{ selectedCluster.name }}</span>
                <EnvironmentBadge :kind="envKind(selectedCluster.environmentKind)" />
                <span class="text-[11px] text-ink-muted">
                  · {{ clusterConnected ? 'Connected' : clusterConnecting ? 'Connecting…' : 'Disconnected' }}
                </span>
              </div>
              <button
                v-if="!clusterConnected"
                type="button"
                class="rounded-md border border-line bg-surface-3 px-2.5 py-1 text-[11px] font-medium text-ink hover:border-brand/50 disabled:opacity-40"
                :disabled="loadingNs || clusterConnecting"
                @click="connectClusterNow"
              >
                {{ clusterConnecting || loadingNs ? 'Connecting…' : 'Connect cluster' }}
              </button>
            </div>
          </div>

          <!-- Searchable namespace selection -->
          <div class="space-y-2">
            <div class="flex items-center justify-between">
              <span class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
                Authorized namespaces
              </span>
              <label class="flex cursor-pointer items-center gap-1.5 text-xs text-ink">
                <input v-model="allNamespaces" type="checkbox" class="rounded accent-brand" />
                <span>Allow all namespaces (opt-in)</span>
              </label>
            </div>

            <template v-if="!allNamespaces">
              <!-- Selected namespace pills -->
              <div v-if="selectedNs.length > 0" class="flex flex-wrap gap-1.5 rounded-lg border border-line bg-surface-2/40 p-2">
                <span
                  v-for="ns in selectedNs"
                  :key="ns"
                  class="inline-flex items-center gap-1 rounded-md border border-brand/40 bg-brand/15 px-2 py-0.5 font-mono text-[11px] text-ink"
                >
                  {{ ns }}
                  <button
                    type="button"
                    class="text-ink-muted hover:text-ink"
                    :aria-label="`Remove ${ns}`"
                    @click="toggleNamespace(ns)"
                  >
                    ×
                  </button>
                </span>
              </div>

              <!-- Search discovered namespaces -->
              <div v-if="nsOptions.length > 0" class="rounded-xl border border-line bg-surface-2/60">
                <div class="border-b border-line px-3 py-1.5">
                  <input
                    v-model="nsQuery"
                    class="w-full bg-transparent text-xs text-ink outline-none placeholder:text-ink-faint"
                    placeholder="Filter cluster namespaces…"
                  />
                </div>
                <div class="max-h-36 overflow-y-auto p-2 flex flex-wrap gap-1.5">
                  <button
                    v-for="ns in filteredNsOptions"
                    :key="ns"
                    type="button"
                    class="rounded-md border px-2 py-0.5 font-mono text-[11px] transition-colors"
                    :class="
                      selectedNs.includes(ns)
                        ? 'border-brand bg-brand/15 text-ink'
                        : 'border-line bg-surface-2 text-ink-muted hover:text-ink'
                    "
                    @click="toggleNamespace(ns)"
                  >
                    {{ ns }}
                  </button>
                  <p v-if="filteredNsOptions.length === 0" class="px-1 py-1 text-[11px] text-ink-faint">
                    No matching namespaces.
                  </p>
                </div>
              </div>

              <!-- Manual namespace input (fallback or custom addition) -->
              <div class="flex gap-2">
                <input
                  v-model="manualNsInput"
                  class="flex-1 rounded-lg border border-line bg-surface-2 px-3 py-1.5 font-mono text-xs text-ink outline-none focus:border-brand"
                  placeholder="Type namespace name(s), e.g. default, payments"
                  @keydown.enter.prevent="addManualNamespace"
                />
                <button
                  type="button"
                  class="rounded-lg border border-line bg-surface-3 px-3 py-1.5 text-xs font-medium text-ink hover:border-line-strong"
                  @click="addManualNamespace"
                >
                  Add
                </button>
              </div>
            </template>
            <div v-else class="rounded-lg border border-warn/40 bg-warn/10 px-3 py-2 text-[11px] text-ink-muted">
              This agent will be permitted to read authorized resource kinds across every namespace in <strong class="text-ink">{{ selectedCluster?.name }}</strong>.
            </div>
          </div>

          <!-- Production opt-in -->
          <label
            v-if="isProduction"
            class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-warn/50 bg-warn/10 px-3.5 py-2.5 text-xs text-ink"
          >
            <input v-model="productionAck" type="checkbox" class="mt-0.5 rounded accent-brand" />
            <span>
              <strong>Production cluster confirmation:</strong> I intend to grant read-only AI inspection access to this production environment.
            </span>
          </label>
        </div>

        <!-- STEP 3: PERMISSIONS -->
        <div v-else-if="step === 3" class="space-y-4">
          <!-- Safe permission presets with explicit preview -->
          <div class="space-y-2">
            <div class="flex items-center justify-between">
              <span class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
                Safe permission presets
              </span>
              <span class="text-[11px] text-ink-muted">
                {{ selectedPerms.size }} resource{{ selectedPerms.size === 1 ? '' : 's' }} selected · Secrets &amp; mutations prohibited
              </span>
            </div>
            <div class="grid gap-2 sm:grid-cols-3">
              <button
                v-for="preset in PERMISSION_PRESETS"
                :key="preset.id"
                type="button"
                class="rounded-xl border p-2.5 text-left transition-colors"
                :class="
                  previewPreset?.id === preset.id
                    ? 'border-brand bg-brand/10 text-ink'
                    : 'border-line bg-surface-2/60 text-ink-muted hover:border-line-strong hover:text-ink'
                "
                @click="applyPermissionPreset(preset)"
              >
                <p class="font-semibold text-ink">{{ preset.label }}</p>
                <p class="mt-0.5 text-[10px] leading-snug text-ink-muted">{{ preset.description }}</p>
              </button>
            </div>
          </div>

          <!-- Category tree (only implemented permissions from catalog) -->
          <div class="space-y-2">
            <div
              v-for="g in grantableGroups"
              :key="g.key"
              class="rounded-xl border border-line bg-surface-2/50"
            >
              <button
                type="button"
                class="flex w-full items-center gap-2.5 px-3.5 py-2 text-left text-xs font-medium text-ink"
                @click="expandedGroups[g.key] = !expandedGroups[g.key]"
              >
                <input
                  type="checkbox"
                  class="rounded accent-brand"
                  :checked="groupChecked(g)"
                  :indeterminate="groupIndeterminate(g)"
                  @click.stop
                  @change="toggleGroupSelection(g, ($event.target as HTMLInputElement).checked)"
                />
                <span>{{ g.title }}</span>
                <span class="rounded bg-surface-3 px-1.5 py-0.5 text-[10px] text-ink-muted">
                  {{ groupSelectedCount(g) }}/{{ g.permissions.length }}
                </span>
                <span class="ml-auto text-ink-faint">{{ expandedGroups[g.key] ? '▾' : '▸' }}</span>
              </button>

              <ul
                v-show="expandedGroups[g.key]"
                class="grid gap-1.5 border-t border-line/70 px-3.5 py-2.5 sm:grid-cols-2"
              >
                <li v-for="p in g.permissions" :key="p.id">
                  <label class="flex cursor-pointer items-center gap-2 text-xs text-ink">
                    <input
                      type="checkbox"
                      class="rounded accent-brand"
                      :checked="selectedPerms.has(p.id)"
                      @change="togglePermission(p.id)"
                    />
                    <span>{{ p.title }}</span>
                    <span v-if="p.clusterScoped" class="text-[10px] text-warn">· cluster-scoped</span>
                  </label>
                </li>
              </ul>
            </div>
          </div>

          <!-- Explicit cluster-scoped opt-in acknowledgement -->
          <label
            v-if="hasClusterScopedSelection"
            class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-line-strong bg-surface-2 px-3.5 py-2.5 text-xs text-ink"
          >
            <input v-model="clusterScopedAck" type="checkbox" class="mt-0.5 rounded accent-brand" />
            <span>
              <strong>Allow cluster-scoped inventory:</strong> Required to inspect non-namespaced resources such as Nodes.
            </span>
          </label>
        </div>

        <!-- STEP 4: REVIEW & CONNECT -->
        <div v-else-if="step === 4" class="space-y-4">
          <dl class="divide-y divide-line rounded-xl border border-line bg-surface-2/60 text-xs">
            <div class="grid grid-cols-[8.5rem_1fr] gap-3 px-3.5 py-2">
              <dt class="text-ink-muted">Agent</dt>
              <dd class="flex items-center gap-2 font-semibold text-ink">
                <AgentIcon :kind="activePresetOption.icon" size="sm" />
                <span>{{ displayName }}</span>
              </dd>
            </div>
            <div class="grid grid-cols-[8.5rem_1fr] gap-3 px-3.5 py-2">
              <dt class="text-ink-muted">Transport</dt>
              <dd class="text-ink">
                {{ transportKind === 'local' ? 'Local stdio (desktop socket)' : 'Remote Streamable HTTP (rmcp_ bearer)' }}
              </dd>
            </div>
            <div class="grid grid-cols-[8.5rem_1fr] gap-3 px-3.5 py-2">
              <dt class="text-ink-muted">Cluster</dt>
              <dd class="flex items-center gap-2 text-ink">
                <span class="font-medium">{{ selectedCluster?.name }}</span>
                <EnvironmentBadge v-if="selectedCluster" :kind="envKind(selectedCluster.environmentKind)" />
              </dd>
            </div>
            <div class="grid grid-cols-[8.5rem_1fr] gap-3 px-3.5 py-2">
              <dt class="text-ink-muted">Namespaces</dt>
              <dd class="font-mono text-[11px] text-ink">
                {{ allNamespaces ? 'All namespaces (explicit opt-in)' : selectedNs.join(', ') }}
              </dd>
            </div>
            <div class="grid grid-cols-[8.5rem_1fr] gap-3 px-3.5 py-2">
              <dt class="text-ink-muted">Permissions ({{ selectedPermTitles.length }})</dt>
              <dd class="text-ink">{{ selectedPermTitles.join(', ') }}</dd>
            </div>
            <div class="grid grid-cols-[8.5rem_1fr] gap-3 px-3.5 py-2">
              <dt class="text-ink-muted">Capabilities</dt>
              <dd class="text-ink-muted">
                Read-only observe
                <span v-if="allNamespaces"> · All namespaces</span>
                <span v-if="hasClusterScopedSelection"> · Cluster-scoped inventory</span>
              </dd>
            </div>
            <div v-if="transportKind === 'remote'" class="grid grid-cols-[8.5rem_1fr] gap-3 px-3.5 py-2">
              <dt class="text-ink-muted">Remote endpoint</dt>
              <dd class="font-mono text-[11px] text-ink">{{ effectiveRemoteEndpoint }}</dd>
            </div>
          </dl>

          <!-- Human-friendly duration pickers -->
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="block">
              <span class="text-[11px] font-semibold text-ink-muted">Grant access duration</span>
              <select
                v-model.number="grantDurationMin"
                class="mt-1 w-full rounded-lg border border-line bg-surface-2 px-3 py-1.5 text-xs text-ink outline-none focus:border-brand"
              >
                <option v-for="opt in GRANT_DURATION_OPTIONS" :key="opt.minutes" :value="opt.minutes">
                  {{ opt.label }}
                </option>
              </select>
            </label>

            <label v-if="transportKind === 'remote'" class="block">
              <span class="text-[11px] font-semibold text-ink-muted">Remote bearer TTL ceiling</span>
              <select
                v-model.number="remoteDurationMin"
                class="mt-1 w-full rounded-lg border border-line bg-surface-2 px-3 py-1.5 text-xs text-ink outline-none focus:border-brand"
              >
                <option v-for="opt in REMOTE_BEARER_DURATION_OPTIONS" :key="opt.minutes" :value="opt.minutes">
                  {{ opt.label }}
                </option>
              </select>
            </label>
          </div>

          <p class="text-[11px] text-ink-faint">
            Effective access window: <strong class="text-ink">{{ effectiveDurationSummary }}</strong>.
          </p>

          <!-- Listener notice if remote HTTP is currently disabled -->
          <label
            v-if="transportKind === 'remote' && !remoteListenerActive"
            class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-line-strong bg-surface-2 px-3.5 py-2.5 text-xs text-ink"
          >
            <input v-model="enableListenerIfOff" type="checkbox" class="mt-0.5 rounded accent-brand" />
            <span>
              Start the loopback HTTP listener (<code class="font-mono">127.0.0.1:{{ remoteSettings.listenPort || 17890 }}</code>) automatically when authorizing this agent.
            </span>
          </label>

          <!-- Privacy acknowledgement -->
          <label class="flex cursor-pointer items-start gap-2.5 rounded-xl border border-line bg-surface-2/60 px-3.5 py-2.5 text-xs text-ink">
            <input v-model="privacyAck" type="checkbox" class="mt-0.5 rounded accent-brand" />
            <span>
              Resource names and safe health summaries in the authorized scope may be sent to <strong>{{ displayName }}</strong> and its model provider. Secrets, raw manifests, and cluster credentials are never exported.
            </span>
          </label>
        </div>

        <!-- DONE: CONNECTION INSTRUCTIONS -->
        <div v-else-if="step === 'done'" class="space-y-4">
          <div class="rounded-xl border border-ok/40 bg-ok/10 px-3.5 py-2.5 text-xs text-ink">
            Access authorized for <strong>{{ completedGrant?.clientLabel }}</strong> on <strong>{{ completedGrant?.clusterName }}</strong>.
          </div>

          <!-- Local stdio instructions -->
          <template v-if="transportKind === 'local'">
            <div class="space-y-2">
              <div class="flex items-center justify-between">
                <span class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
                  MCP client configuration (mcp.json)
                </span>
                <button
                  type="button"
                  class="rounded-md bg-brand px-2.5 py-1 text-[11px] font-semibold text-surface-1 hover:bg-brand-strong"
                  @click="copySnippet('Client configuration', completedLocalJson)"
                >
                  Copy client configuration
                </button>
              </div>
              <pre class="overflow-x-auto rounded-xl border border-line bg-surface-2 p-3 font-mono text-[11px] text-ink">{{ completedLocalJson }}</pre>
              <p class="text-[11px] text-ink-muted">
                Keep Biebie Kube open while your agent uses this connection.
              </p>
            </div>
          </template>

          <!-- Remote HTTP instructions & one-time bearer -->
          <template v-else-if="completedRemote">
            <div class="space-y-2 rounded-xl border border-line bg-surface-2/60 p-3.5">
              <div class="flex items-center justify-between gap-2">
                <div>
                  <p class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">MCP endpoint URL</p>
                  <p class="mt-0.5 font-mono text-xs text-ink">{{ effectiveRemoteEndpoint }}</p>
                </div>
                <button
                  type="button"
                  class="rounded-lg border border-line px-2.5 py-1 text-[11px] text-ink hover:border-brand/50"
                  @click="copySnippet('Endpoint URL', effectiveRemoteEndpoint)"
                >
                  Copy endpoint
                </button>
              </div>
              <p v-if="!remoteOverview?.publicEndpoint" class="text-[11px] text-warn">
                No public HTTPS hostname is configured yet — set your tunnel hostname in the Connections tab before connecting a cloud agent.
              </p>
            </div>

            <div class="space-y-2 rounded-xl border border-warn/50 bg-warn/10 p-3.5">
              <div class="flex items-center justify-between gap-2">
                <p class="font-semibold text-ink">Bearer credential (copy now — shown once)</p>
                <button
                  type="button"
                  class="rounded-md bg-brand px-2.5 py-1 text-[11px] font-semibold text-surface-1 hover:bg-brand-strong"
                  @click="copySnippet('Bearer credential', completedRemote.bearer)"
                >
                  Copy bearer
                </button>
              </div>
              <code class="block break-all rounded-lg border border-line bg-surface-1 px-3 py-2 font-mono text-[11px] text-ink">
                {{ completedRemote.bearer }}
              </code>
              <p class="text-[11px] text-ink-muted">
                Pass as <code class="font-mono">Authorization: Bearer {{ completedRemote.bearer.slice(0, 10) }}…</code>. Only a SHA-256 digest is stored on disk; once you close this dialog, the secret cannot be viewed again.
              </p>
            </div>
          </template>
        </div>
      </div>

      <!-- Footer Navigation -->
      <footer class="flex items-center justify-between border-t border-line bg-surface-2 px-5 py-3">
        <button
          v-if="step !== 1 && step !== 'done'"
          type="button"
          class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-muted hover:text-ink"
          :disabled="submitting"
          @click="prevStep"
        >
          Back
        </button>
        <span v-else />

        <div class="flex items-center gap-2">
          <button
            v-if="step === 1 || step === 2 || step === 3"
            type="button"
            class="rounded-lg bg-brand px-3.5 py-1.5 text-xs font-semibold text-surface-1 hover:bg-brand-strong"
            @click="nextStep"
          >
            Continue
          </button>
          <button
            v-else-if="step === 4"
            type="button"
            class="rounded-lg bg-brand px-3.5 py-1.5 text-xs font-semibold text-surface-1 hover:bg-brand-strong disabled:opacity-40"
            :disabled="submitting"
            @click="completeAuthorize"
          >
            {{ submitting ? 'Authorizing…' : 'Authorize & connect' }}
          </button>
          <button
            v-else
            type="button"
            class="rounded-lg bg-brand px-3.5 py-1.5 text-xs font-semibold text-surface-1 hover:bg-brand-strong"
            @click="emit('close')"
          >
            Finish
          </button>
        </div>
      </footer>
    </div>
  </div>
</template>
