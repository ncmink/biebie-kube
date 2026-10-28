<script setup lang="ts">
import { computed } from 'vue'

import type { RotationBinding } from '@/types'

const props = defineProps<{ bindings: RotationBinding[] }>()

const allOk = computed(
  () =>
    props.bindings.length > 0 &&
    props.bindings.every((b) => b.skipped || (b.present && !b.misconfigured)),
)
</script>

<template>
  <div class="rounded-xl border border-line bg-surface-2 p-4 text-xs">
    <h3 class="font-semibold text-ink">CSR auto-approval bindings</h3>
    <p v-if="allOk" class="mt-1.5 leading-relaxed text-ink-muted">
      <span class="font-medium text-ok">✓ Ready</span>
      — kubelet certificate requests should be approved automatically.
    </p>
    <ul v-else class="mt-2 space-y-2">
      <li v-for="b in bindings" :key="b.clusterRoleBinding" class="rounded-lg border border-line/80 bg-surface-1 px-3 py-2">
        <p class="font-mono text-ink">{{ b.clusterRoleBinding }}</p>
        <p v-if="b.skipped" class="mt-1 text-ink-muted">{{ b.skipReason }}</p>
        <p v-else :class="b.present && !b.misconfigured ? 'text-ok' : 'text-warn'">
          {{ b.present ? (b.misconfigured ? 'Present but misconfigured' : '✓ Present') : '✗ Missing' }}
          <span v-if="b.detail" class="text-ink-muted"> — {{ b.detail }}</span>
        </p>
      </li>
    </ul>
  </div>
</template>
