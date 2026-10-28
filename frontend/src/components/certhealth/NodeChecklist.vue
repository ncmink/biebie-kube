<script setup lang="ts">
import CertStatusBadge from '@/components/certhealth/CertStatusBadge.vue'
import type { NodeCertSummary } from '@/types'

defineProps<{ nodes: NodeCertSummary[] }>()

function formatDate(value?: string | null) {
  if (!value) return ''
  return new Date(value).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })
}

function formatTime(value?: string | null) {
  if (!value) return ''
  return new Date(value).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}

const sourceLabel: Record<string, string> = {
  imported: 'Pasted',
  event: 'Event',
  metrics: 'Prometheus',
  api: 'API',
  observed: 'TLS',
}
</script>

<template>
  <div class="overflow-x-auto rounded-xl border border-line">
    <table class="w-full min-w-[820px] text-left text-xs">
      <thead class="border-b border-line bg-surface-2 text-[10px] uppercase tracking-wider text-ink-faint">
        <tr>
          <th class="px-3 py-2 font-semibold">Node</th>
          <th class="px-3 py-2 font-semibold">Coverage</th>
          <th class="px-3 py-2 font-semibold">Kubelet client cert</th>
          <th class="px-3 py-2 font-semibold">Source · observed</th>
          <th class="px-3 py-2 font-semibold">Rotation</th>
          <th class="px-3 py-2 font-semibold">Control plane certs</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="n in nodes" :key="n.nodeName" class="border-b border-line/60 align-top last:border-0">
          <td class="px-3 py-2.5">
            <span class="font-mono font-medium text-ink" :title="n.nodeName">{{ n.displayName || n.nodeName }}</span>
            <span class="block text-[11px] text-ink-muted">
              {{ n.role === 'control-plane' ? 'Control plane' : 'Worker' }}
              <template v-if="n.kubeletVersion"> · {{ n.kubeletVersion }}</template>
            </span>
          </td>
          <td class="px-3 py-2.5">
            <CertStatusBadge :status="n.coverage" />
            <span v-if="n.coverage !== 'checked'" class="mt-0.5 block max-w-48 text-[11px] leading-snug text-ink-muted">
              {{ n.coverageReason }}
            </span>
          </td>
          <td class="px-3 py-2.5">
            <template v-if="n.kubeletClient?.notAfter">
              <span class="font-mono text-ink">{{ formatDate(n.kubeletClient.notAfter) }}</span>
              <span class="ml-1.5"><CertStatusBadge :status="n.kubeletClient.status" /></span>
              <span v-if="n.kubeletClient.daysRemaining != null" class="block text-[11px] text-ink-muted">
                {{ n.kubeletClient.daysRemaining }} days left
              </span>
            </template>
            <span v-else-if="n.coverage === 'not_applicable'" class="text-ink-faint">N/A</span>
            <span v-else class="text-warn">Unknown</span>
          </td>
          <td class="px-3 py-2.5 text-[11px]">
            <template v-if="n.kubeletClient">
              <span class="text-ink">{{ sourceLabel[n.kubeletClient.source] ?? n.kubeletClient.source }}</span>
              <span class="ml-1"><CertStatusBadge :status="n.kubeletClient.freshness" /></span>
              <span class="block text-ink-muted">{{ formatTime(n.kubeletClient.collectedAt) }}</span>
              <span class="block max-w-56 truncate text-ink-faint" :title="n.kubeletClient.provenance">{{ n.kubeletClient.provenance }}</span>
            </template>
            <span v-else class="text-ink-faint">—</span>
          </td>
          <td class="px-3 py-2.5">
            <CertStatusBadge :status="n.rotation?.state" />
            <span class="mt-0.5 block max-w-64 text-[11px] leading-snug text-ink-muted">{{ n.rotation?.reason }}</span>
            <span v-if="n.advisory" class="mt-1 block max-w-64 text-[11px] leading-snug text-warn">{{ n.advisory }}</span>
          </td>
          <td class="px-3 py-2.5">
            <CertStatusBadge :status="n.controlPlane" />
            <span v-if="n.controlPlaneAt" class="block text-[11px] text-ink-muted">{{ formatTime(n.controlPlaneAt) }}</span>
          </td>
        </tr>
        <tr v-if="!nodes.length">
          <td colspan="6" class="px-3 py-4 text-ink-muted">Could not load node list</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
