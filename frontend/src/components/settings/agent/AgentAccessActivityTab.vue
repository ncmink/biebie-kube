<script setup lang="ts">
import { computed, ref } from 'vue'
import type { McpActivityEntry } from '@bindings/biebie-kube/internal/domain'
import type { Cluster } from '@/types'
import {
  describeMcpTool,
  describeTransport,
  groupActivityEntries,
  normalizeDisplayName,
  type GroupedActivityItem,
} from './agentAccessModel'

const props = defineProps<{
  activity: McpActivityEntry[]
  clusters: Cluster[]
}>()

const filterAgent = ref('')
const filterTransport = ref('')
const filterCluster = ref('')
const filterNamespace = ref('')
const filterTool = ref('')
const filterOutcome = ref('')
const filterTimeRange = ref<'all' | '15m' | '1h' | '24h'>('all')

const expandedId = ref<string | null>(null)

const clusterNameById = computed(() => {
  const m = new Map<string, string>()
  for (const c of props.clusters) m.set(c.id, c.name)
  return m
})

const distinctAgents = computed(() => {
  const s = new Set<string>()
  for (const a of props.activity) {
    if (a.clientLabel) s.add(normalizeDisplayName(a.clientLabel))
  }
  return [...s].sort()
})

const distinctClusters = computed(() => {
  const s = new Set<string>()
  for (const a of props.activity) {
    if (a.clusterId) s.add(a.clusterId)
  }
  return [...s]
})

const distinctNamespaces = computed(() => {
  const s = new Set<string>()
  for (const a of props.activity) {
    if (a.namespace) s.add(a.namespace)
  }
  return [...s].sort()
})

const distinctTools = computed(() => {
  const s = new Set<string>()
  for (const a of props.activity) {
    if (a.tool) s.add(a.tool)
  }
  return [...s]
})

const filteredEntries = computed(() => {
  const now = Date.now()
  let maxAgeMs = 0
  if (filterTimeRange.value === '15m') maxAgeMs = 15 * 60_000
  else if (filterTimeRange.value === '1h') maxAgeMs = 60 * 60_000
  else if (filterTimeRange.value === '24h') maxAgeMs = 24 * 60 * 60_000

  return props.activity.filter((entry) => {
    if (filterAgent.value && normalizeDisplayName(entry.clientLabel) !== filterAgent.value) {
      return false
    }
    if (filterTransport.value) {
      const tr = entry.transport || 'bridge'
      if (tr !== filterTransport.value) return false
    }
    if (filterCluster.value && (entry.clusterId ?? '') !== filterCluster.value) {
      return false
    }
    if (filterNamespace.value && (entry.namespace ?? '') !== filterNamespace.value) {
      return false
    }
    if (filterTool.value && entry.tool !== filterTool.value) {
      return false
    }
    if (filterOutcome.value) {
      if (filterOutcome.value === 'ok' && entry.outcome !== 'ok') return false
      if (filterOutcome.value === 'denied' && entry.outcome === 'ok') return false
    }
    if (maxAgeMs > 0) {
      const ts = new Date(String(entry.at)).getTime()
      if (!Number.isNaN(ts) && now - ts > maxAgeMs) return false
    }
    return true
  })
})

const groupedRows = computed<GroupedActivityItem[]>(() => groupActivityEntries(filteredEntries.value))

const hasActiveFilters = computed(() =>
  Boolean(
    filterAgent.value ||
      filterTransport.value ||
      filterCluster.value ||
      filterNamespace.value ||
      filterTool.value ||
      filterOutcome.value ||
      filterTimeRange.value !== 'all',
  ),
)

function clearFilters() {
  filterAgent.value = ''
  filterTransport.value = ''
  filterCluster.value = ''
  filterNamespace.value = ''
  filterTool.value = ''
  filterOutcome.value = ''
  filterTimeRange.value = 'all'
}

function toggleExpand(id: string) {
  expandedId.value = expandedId.value === id ? null : id
}

function formatTime(raw: unknown): string {
  const d = new Date(String(raw))
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleTimeString([], { hour12: false })
}
</script>

<template>
  <div class="space-y-3 text-xs">
    <!-- Filter bar -->
    <div class="flex flex-wrap items-center gap-2 rounded-xl border border-line bg-surface-2/60 p-2.5">
      <select
        v-model="filterAgent"
        class="rounded-lg border border-line bg-surface-2 px-2.5 py-1 text-xs text-ink outline-none focus:border-brand"
        aria-label="Filter by agent"
      >
        <option value="">All agents</option>
        <option v-for="ag in distinctAgents" :key="ag" :value="ag">{{ ag }}</option>
      </select>

      <select
        v-model="filterTransport"
        class="rounded-lg border border-line bg-surface-2 px-2.5 py-1 text-xs text-ink outline-none focus:border-brand"
        aria-label="Filter by transport"
      >
        <option value="">All transports</option>
        <option value="bridge">Local stdio</option>
        <option value="http">Remote HTTP</option>
      </select>

      <select
        v-model="filterCluster"
        class="rounded-lg border border-line bg-surface-2 px-2.5 py-1 text-xs text-ink outline-none focus:border-brand"
        aria-label="Filter by cluster"
      >
        <option value="">All clusters</option>
        <option v-for="cid in distinctClusters" :key="cid" :value="cid">
          {{ clusterNameById.get(cid) || cid }}
        </option>
      </select>

      <select
        v-if="distinctNamespaces.length > 0"
        v-model="filterNamespace"
        class="rounded-lg border border-line bg-surface-2 px-2.5 py-1 text-xs text-ink outline-none focus:border-brand"
        aria-label="Filter by namespace"
      >
        <option value="">All namespaces</option>
        <option v-for="ns in distinctNamespaces" :key="ns" :value="ns">{{ ns }}</option>
      </select>

      <select
        v-model="filterTool"
        class="rounded-lg border border-line bg-surface-2 px-2.5 py-1 text-xs text-ink outline-none focus:border-brand"
        aria-label="Filter by action"
      >
        <option value="">All actions</option>
        <option v-for="t in distinctTools" :key="t" :value="t">
          {{ describeMcpTool(t).action }} ({{ t }})
        </option>
      </select>

      <select
        v-model="filterOutcome"
        class="rounded-lg border border-line bg-surface-2 px-2.5 py-1 text-xs text-ink outline-none focus:border-brand"
        aria-label="Filter by outcome"
      >
        <option value="">All outcomes</option>
        <option value="ok">Succeeded</option>
        <option value="denied">Denied / Error</option>
      </select>

      <select
        v-model="filterTimeRange"
        class="rounded-lg border border-line bg-surface-2 px-2.5 py-1 text-xs text-ink outline-none focus:border-brand"
        aria-label="Filter by time range"
      >
        <option value="all">Session history</option>
        <option value="15m">Last 15 minutes</option>
        <option value="1h">Last hour</option>
        <option value="24h">Last 24 hours</option>
      </select>

      <button
        v-if="hasActiveFilters"
        type="button"
        class="ml-auto rounded-md border border-line px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
        @click="clearFilters"
      >
        Reset
      </button>
    </div>

    <!-- Empty states -->
    <div
      v-if="activity.length === 0"
      class="rounded-xl border border-line bg-surface-2/60 px-6 py-10 text-center text-xs text-ink-muted"
    >
      No MCP requests observed in this desktop session yet.
    </div>

    <div
      v-else-if="groupedRows.length === 0"
      class="rounded-xl border border-line bg-surface-2/60 px-6 py-8 text-center text-xs text-ink-muted"
    >
      No activity entries match the selected filters.
    </div>

    <!-- Operational Activity Table -->
    <div v-else class="overflow-hidden rounded-xl border border-line bg-surface-2/60">
      <div class="max-h-96 overflow-auto">
        <table class="w-full border-collapse text-left text-xs">
          <thead class="sticky top-0 z-10 border-b border-line bg-surface-2 text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
            <tr>
              <th class="px-3.5 py-2">Time</th>
              <th class="px-3 py-2">Agent</th>
              <th class="px-3 py-2">Transport</th>
              <th class="px-3 py-2">Action</th>
              <th class="px-3 py-2">Target scope</th>
              <th class="px-3.5 py-2 text-right">Outcome</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-line/60">
            <template v-for="group in groupedRows" :key="group.id">
              <tr
                class="cursor-pointer transition-colors hover:bg-surface-3/40"
                @click="toggleExpand(group.id)"
              >
                <td class="px-3.5 py-2 font-mono text-[11px] text-ink-muted whitespace-nowrap">
                  {{ formatTime(group.lastAt) }}
                </td>
                <td class="px-3 py-2 font-medium text-ink">
                  {{ normalizeDisplayName(group.latest.clientLabel) }}
                </td>
                <td class="px-3 py-2 text-ink-muted whitespace-nowrap">
                  {{ describeTransport(group.latest.transport) }}
                </td>
                <td class="px-3 py-2">
                  <span class="font-medium text-ink">{{ describeMcpTool(group.latest.tool).action }}</span>
                  <code class="ml-1.5 font-mono text-[10px] text-ink-faint">{{ group.latest.tool }}</code>
                </td>
                <td class="px-3 py-2 text-ink-muted">
                  <span v-if="group.latest.clusterId" class="text-ink">
                    {{ clusterNameById.get(group.latest.clusterId) || group.latest.clusterId }}
                  </span>
                  <span v-if="group.latest.namespace" class="font-mono text-[11px]">
                    · {{ group.latest.namespace }}
                  </span>
                  <span v-if="group.latest.kind" class="font-mono text-[11px] text-ink-faint">
                    / {{ group.latest.kind }}
                  </span>
                  <span v-if="!group.latest.clusterId && !group.latest.namespace" class="text-ink-faint">—</span>
                </td>
                <td class="px-3.5 py-2 text-right whitespace-nowrap">
                  <span
                    class="inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[10px] font-semibold"
                    :class="
                      group.latest.outcome === 'ok'
                        ? 'border-ok/40 bg-ok/10 text-ok'
                        : 'border-bad/40 bg-bad/10 text-bad'
                    "
                  >
                    {{ group.latest.outcome === 'ok' ? 'OK' : group.latest.outcome }}
                  </span>
                  <span
                    v-if="group.count > 1"
                    class="ml-1 rounded bg-surface-3 px-1.5 py-0.5 font-mono text-[10px] text-ink-muted"
                    title="Repeated identical failures grouped"
                  >
                    ×{{ group.count }}
                  </span>
                </td>
              </tr>

              <!-- Expandable metadata-only event details -->
              <tr v-if="expandedId === group.id" class="bg-surface-2/90">
                <td colspan="6" class="px-4 py-2.5 text-[11px] text-ink-muted">
                  <div class="grid gap-2 sm:grid-cols-3 font-mono">
                    <div>
                      <span class="text-ink-faint">Grant ID:</span>
                      <span class="ml-1 text-ink">{{ group.latest.grantId || '—' }}</span>
                    </div>
                    <div v-if="group.latest.publicationId">
                      <span class="text-ink-faint">Publication ID:</span>
                      <span class="ml-1 text-ink">{{ group.latest.publicationId }}</span>
                    </div>
                    <div>
                      <span class="text-ink-faint">Duration:</span>
                      <span class="ml-1 text-ink">{{ group.latest.durationMs ?? 0 }} ms</span>
                    </div>
                  </div>
                  <p v-if="group.latest.denialReason" class="mt-1.5 text-bad font-sans">
                    Reason: {{ group.latest.denialReason }}
                  </p>
                  <p v-if="group.count > 1" class="mt-1 text-ink-faint font-sans">
                    Grouped {{ group.count }} consecutive occurrences between {{ formatTime(group.firstAt) }} and {{ formatTime(group.lastAt) }}.
                  </p>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
      <div class="border-t border-line bg-surface-2/80 px-3.5 py-1.5 text-[11px] text-ink-faint">
        Bounded in-memory audit log (metadata only — resource names, credentials, and payloads are never recorded).
      </div>
    </div>
  </div>
</template>
