<script setup lang="ts">
// Renders certificate, dimension, check, coverage and rotation states with one
// vocabulary so "unknown", "incomplete" and "N/A" never look like "healthy".
const props = defineProps<{ status: string | undefined | null }>()

const label: Record<string, string> = {
  healthy: 'Healthy',
  ok: 'OK',
  warning: 'Expiring soon',
  critical: 'Critical',
  expired: 'Expired',
  unknown: 'Unknown',
  error: 'Error',
  incomplete: 'Incomplete',
  not_applicable: 'N/A',
  not_configured: 'Not configured',
  provider_managed: 'Provider-managed',
  checked: 'Checked',
  stale: 'Stale',
  unchecked: 'Not checked',
  fresh: 'Fresh',
  in_progress: 'In progress',
  stalled: 'Stalled',
  failing: 'Failing',
  due: 'Renewal due',
  not_due: 'Not due',
}

const classes: Record<string, string> = {
  healthy: 'bg-ok/15 text-ok',
  ok: 'bg-ok/15 text-ok',
  checked: 'bg-ok/15 text-ok',
  fresh: 'bg-ok/15 text-ok',
  not_due: 'bg-ok/15 text-ok',
  warning: 'bg-warn/15 text-warn',
  due: 'bg-warn/15 text-warn',
  in_progress: 'bg-warn/15 text-warn',
  incomplete: 'bg-warn/15 text-warn',
  stale: 'bg-warn/15 text-warn',
  unchecked: 'bg-warn/15 text-warn',
  critical: 'bg-bad/15 text-bad',
  failing: 'bg-bad/15 text-bad',
  stalled: 'bg-bad/15 text-bad',
  error: 'bg-bad/15 text-bad',
  expired: 'bg-bad/20 text-bad',
  unknown: 'bg-surface-3 text-ink-muted',
  not_applicable: 'bg-surface-3 text-ink-faint',
  not_configured: 'bg-surface-3 text-ink-faint',
  provider_managed: 'bg-brand/15 text-brand',
}
</script>

<template>
  <span
    class="inline-flex whitespace-nowrap rounded px-1.5 py-0.5 text-[10px] font-semibold tracking-wide"
    :class="classes[props.status ?? ''] ?? classes.unknown"
  >
    {{ label[props.status ?? ''] ?? 'Unknown' }}
  </span>
</template>
