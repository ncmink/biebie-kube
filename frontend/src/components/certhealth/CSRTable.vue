<script setup lang="ts">
import type { CSRRecord } from '@/types'

defineProps<{ csrs: CSRRecord[] }>()
</script>

<template>
  <div class="overflow-x-auto rounded-xl border border-line">
    <table class="w-full min-w-[640px] text-left text-xs">
      <thead class="border-b border-line bg-surface-2 text-[10px] uppercase tracking-wider text-ink-faint">
        <tr>
          <th class="px-3 py-2 font-semibold">Name</th>
          <th class="px-3 py-2 font-semibold">State</th>
          <th class="px-3 py-2 font-semibold">Signer</th>
          <th class="px-3 py-2 font-semibold">Node</th>
          <th class="px-3 py-2 font-semibold">Age</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="!csrs.length">
          <td colspan="5" class="px-3 py-4 text-ink-muted">No certificate signing requests listed.</td>
        </tr>
        <tr
          v-for="csr in csrs"
          :key="csr.name"
          class="border-b border-line/60 last:border-0"
        >
          <td class="px-3 py-2 font-mono text-ink">{{ csr.name }}</td>
          <td class="px-3 py-2">{{ csr.state }}</td>
          <td class="px-3 py-2 text-ink-muted">{{ csr.signerName }}</td>
          <td class="px-3 py-2 font-mono">{{ csr.nodeName || '—' }}</td>
          <td class="px-3 py-2 text-ink-muted">{{ csr.age }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
