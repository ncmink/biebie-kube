<script setup lang="ts">
import type { AgentIconKind } from './agentAccessModel'

withDefaults(
  defineProps<{
    kind: AgentIconKind
    size?: 'sm' | 'md'
  }>(),
  { size: 'md' },
)
</script>

<template>
  <span
    class="inline-flex shrink-0 items-center justify-center rounded-lg border border-line bg-surface-3 text-ink"
    :class="size === 'sm' ? 'size-6' : 'size-8'"
    aria-hidden="true"
  >
    <!-- Cursor: cube / terminal cursor -->
    <svg
      v-if="kind === 'cursor'"
      viewBox="0 0 24 24"
      :class="size === 'sm' ? 'size-3.5' : 'size-4'"
      fill="none"
      stroke="currentColor"
      stroke-width="1.75"
      stroke-linecap="round"
      stroke-linejoin="round"
    >
      <path d="M5 4l14 8-6.5 2L9 20.5 5 4z" />
    </svg>

    <!-- Claude Code: spark / asterisk -->
    <svg
      v-else-if="kind === 'claude'"
      viewBox="0 0 24 24"
      :class="size === 'sm' ? 'size-3.5' : 'size-4'"
      fill="none"
      stroke="currentColor"
      stroke-width="1.75"
      stroke-linecap="round"
    >
      <path d="M12 3v18M4.2 7.5l15.6 9M19.8 7.5l-15.6 9" />
    </svg>

    <!-- Codex: code brackets -->
    <svg
      v-else-if="kind === 'codex'"
      viewBox="0 0 24 24"
      :class="size === 'sm' ? 'size-3.5' : 'size-4'"
      fill="none"
      stroke="currentColor"
      stroke-width="1.75"
      stroke-linecap="round"
      stroke-linejoin="round"
    >
      <polyline points="8 6 2 12 8 18" />
      <polyline points="16 6 22 12 16 18" />
      <line x1="13.5" y1="4" x2="10.5" y2="20" />
    </svg>

    <!-- Gemini: four-point star -->
    <svg
      v-else-if="kind === 'gemini'"
      viewBox="0 0 24 24"
      :class="size === 'sm' ? 'size-3.5' : 'size-4'"
      fill="none"
      stroke="currentColor"
      stroke-width="1.75"
      stroke-linejoin="round"
    >
      <path d="M12 3c1.5 5.2 3.8 7.5 9 9-5.2 1.5-7.5 3.8-9 9-1.5-5.2-3.8-7.5-9-9 5.2-1.5 7.5-3.8 9-9z" />
    </svg>

    <!-- Grok: orbital slash -->
    <svg
      v-else-if="kind === 'grok'"
      viewBox="0 0 24 24"
      :class="size === 'sm' ? 'size-3.5' : 'size-4'"
      fill="none"
      stroke="currentColor"
      stroke-width="1.75"
      stroke-linecap="round"
    >
      <circle cx="12" cy="12" r="7" />
      <path d="M6 18L18 6" />
    </svg>

    <!-- Custom: terminal bot -->
    <svg
      v-else
      viewBox="0 0 24 24"
      :class="size === 'sm' ? 'size-3.5' : 'size-4'"
      fill="none"
      stroke="currentColor"
      stroke-width="1.75"
      stroke-linecap="round"
      stroke-linejoin="round"
    >
      <rect x="3" y="5" width="18" height="14" rx="2.5" />
      <path d="M7.5 10l2.5 2-2.5 2M12.5 14h4" />
    </svg>
  </span>
</template>
