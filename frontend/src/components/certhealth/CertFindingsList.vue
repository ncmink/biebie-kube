<script setup lang="ts">
import type { IncidentFinding } from '@/types'

defineProps<{ findings: IncidentFinding[] }>()
</script>

<template>
  <section v-if="findings.length">
    <h3 class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">Findings</h3>
    <article
      v-for="finding in findings"
      :key="finding.ruleId + finding.summary"
      class="mt-3 rounded-lg border border-line bg-surface-2 px-3 py-3"
    >
      <div class="flex items-start justify-between gap-2">
        <h4 class="text-sm font-semibold text-ink">{{ finding.summary }}</h4>
        <span
          class="shrink-0 rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide"
          :class="
            finding.severity === 'critical'
              ? 'bg-bad/15 text-bad'
              : finding.severity === 'warning'
                ? 'bg-warn/15 text-warn'
                : 'bg-surface-3 text-ink-muted'
          "
        >
          {{ finding.severity }}
        </span>
      </div>
      <p class="mt-2 text-xs leading-relaxed text-ink-muted">{{ finding.explanation }}</p>
      <ul v-if="finding.nextSteps?.length" class="mt-2 space-y-1 text-xs text-brand">
        <li v-for="step in finding.nextSteps" :key="step">→ {{ step }}</li>
      </ul>
    </article>
  </section>
</template>
