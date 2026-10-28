<script setup lang="ts">
import { computed } from 'vue'

import CertStatusBadge from '@/components/certhealth/CertStatusBadge.vue'
import type { CertRecord } from '@/types'

const props = defineProps<{ records: CertRecord[]; showNode?: boolean }>()

const hasNode = computed(() => props.showNode || props.records.some((r) => r.node))
const columns = computed(() => (hasNode.value ? 8 : 7))

function formatDate(value?: string | null) {
  if (!value) return '—'
  return new Date(value).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })
}

function formatTime(value?: string | null) {
  if (!value) return '—'
  return new Date(value).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}

function chainTitle(row: CertRecord) {
  return (row.chain ?? []).map((c) => `${c.subject} · ${formatDate(c.notAfter)}`).join('\n')
}
</script>

<template>
  <div class="overflow-x-auto rounded-xl border border-line">
    <table class="w-full min-w-[860px] text-left text-xs">
      <thead class="border-b border-line bg-surface-2 text-[10px] uppercase tracking-wider text-ink-faint">
        <tr>
          <th v-if="hasNode" class="px-3 py-2 font-semibold">Node</th>
          <th class="px-3 py-2 font-semibold">Certificate</th>
          <th class="px-3 py-2 font-semibold">Expires</th>
          <th class="px-3 py-2 font-semibold">Remaining</th>
          <th class="px-3 py-2 font-semibold">Status</th>
          <th class="px-3 py-2 font-semibold">Provenance</th>
          <th class="px-3 py-2 font-semibold">Observed</th>
          <th class="px-3 py-2 font-semibold">Freshness</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="!records.length">
          <td :colspan="columns" class="px-3 py-4 text-ink-muted">No data in this group yet</td>
        </tr>
        <tr
          v-for="(row, i) in records"
          :key="`${row.type}-${row.name}-${row.node}-${i}`"
          class="border-b border-line/60 align-top last:border-0"
        >
          <td v-if="hasNode" class="max-w-40 truncate px-3 py-2 font-mono text-ink" :title="row.node">{{ row.node || '—' }}</td>
          <td class="px-3 py-2">
            <span class="font-mono text-ink">{{ row.name }}</span>
            <span v-if="row.subject" class="block max-w-64 truncate text-[11px] text-ink-faint" :title="row.subject">{{ row.subject }}</span>
            <span v-if="row.chain?.length" class="block text-[11px] text-ink-muted" :title="chainTitle(row)">
              + {{ row.chain.length }} CA in chain
            </span>
            <span v-if="row.endpointKind === 'proxy'" class="block text-[11px] text-warn">Load balancer / proxy certificate</span>
            <span v-if="row.reason" class="block max-w-72 text-[11px] leading-snug text-ink-muted">{{ row.reason }}</span>
          </td>
          <td class="px-3 py-2 font-mono text-ink-muted">{{ formatDate(row.notAfter) }}</td>
          <td class="px-3 py-2 font-mono text-ink">{{ row.daysRemaining != null ? `${row.daysRemaining}d` : '—' }}</td>
          <td class="px-3 py-2"><CertStatusBadge :status="row.status" /></td>
          <td class="px-3 py-2 text-[11px]">
            <span class="block max-w-56 text-ink-muted" :title="row.provenance">{{ row.provenance || row.source }}</span>
            <span v-if="row.type === 'api_endpoint_tls'" class="text-[11px]" :class="row.verified ? 'text-ok' : 'text-bad'">
              {{ row.verified ? 'Verified' : 'Not verified' }}
            </span>
          </td>
          <td class="px-3 py-2 font-mono text-[11px] text-ink-muted">{{ formatTime(row.collectedAt) }}</td>
          <td class="px-3 py-2"><CertStatusBadge :status="row.freshness" /></td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
