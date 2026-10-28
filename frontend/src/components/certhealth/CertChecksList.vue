<script setup lang="ts">
import CertStatusBadge from '@/components/certhealth/CertStatusBadge.vue'
import type { CertCheck } from '@/types'

defineProps<{ checks: CertCheck[] }>()

function formatTime(value?: string | null) {
  if (!value) return ''
  return new Date(value).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}
</script>

<template>
  <ul class="divide-y divide-line/60 overflow-hidden rounded-xl border border-line">
    <li
      v-for="c in checks"
      :key="c.id"
      class="flex flex-wrap items-start gap-x-3 gap-y-1 px-3.5 py-2.5 text-xs"
      :class="c.state === 'not_applicable' ? 'bg-surface-1 opacity-70' : 'bg-surface-2'"
    >
      <span class="w-28 shrink-0 pt-0.5"><CertStatusBadge :status="c.state" /></span>
      <div class="min-w-0 flex-1">
        <div class="flex flex-wrap items-baseline gap-x-2">
          <span class="font-semibold text-ink">{{ c.title }}</span>
          <span class="text-[10px] uppercase tracking-wider text-ink-faint">{{ c.dimension }}</span>
          <span v-if="c.observedAt" class="text-[10px] text-ink-faint">observed {{ formatTime(c.observedAt) }}</span>
        </div>
        <p class="mt-0.5 leading-relaxed text-ink-muted">{{ c.detail }}</p>
        <p v-if="c.action" class="mt-1 leading-relaxed text-brand">→ {{ c.action }}</p>
      </div>
    </li>
  </ul>
</template>
