<script setup lang="ts">
import { computed } from 'vue'

import CertStatusBadge from '@/components/certhealth/CertStatusBadge.vue'
import type { CertDimensions } from '@/types'

const props = defineProps<{ dimensions: CertDimensions }>()

const cards = computed(() => [
  { key: 'expiry', title: 'Expiry', hint: 'Checked certificates only', dim: props.dimensions.expiry },
  { key: 'rotation', title: 'Rotation', hint: 'Needs positive evidence', dim: props.dimensions.rotation },
  { key: 'coverage', title: 'Coverage', hint: 'Nodes with current data', dim: props.dimensions.coverage },
  { key: 'freshness', title: 'Freshness', hint: 'Stale data does not count', dim: props.dimensions.freshness },
])
</script>

<template>
  <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
    <div v-for="c in cards" :key="c.key" class="rounded-xl border border-line bg-surface-2 px-3.5 py-3">
      <div class="flex items-center justify-between gap-2">
        <span class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">{{ c.title }}</span>
        <CertStatusBadge :status="c.dim?.state" />
      </div>
      <p class="mt-1.5 text-xs leading-relaxed text-ink">{{ c.dim?.summary }}</p>
      <p class="mt-1 text-[10px] text-ink-faint">{{ c.hint }}</p>
    </div>
  </div>
</template>
