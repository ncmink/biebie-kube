<script setup lang="ts">
defineProps<{
  allowNewGrants: boolean
  activeGrantCount: number
  remoteCredentialCount: number
}>()

const emit = defineEmits<{
  toggleAllowNewGrants: [enabled: boolean]
  requestRevokeAll: []
}>()
</script>

<template>
  <section class="rounded-xl border border-line bg-surface-2/50 px-4 py-3 text-xs">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="space-y-0.5">
        <h3 class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
          Access policy
        </h3>
        <p class="text-xs text-ink-muted">
          Pausing new grants stops new authorizations while keeping existing grants active until they expire or are revoked.
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2.5">
        <label class="inline-flex cursor-pointer items-center gap-2 rounded-lg border border-line bg-surface-2 px-3 py-1.5 font-medium text-ink">
          <input
            type="checkbox"
            class="rounded accent-brand"
            :checked="allowNewGrants"
            @change="emit('toggleAllowNewGrants', ($event.target as HTMLInputElement).checked)"
          />
          <span>Allow new grants</span>
        </label>

        <button
          type="button"
          class="rounded-lg border border-line px-3 py-1.5 font-medium text-bad hover:border-bad/50 hover:bg-bad/10 disabled:cursor-not-allowed disabled:opacity-40"
          :disabled="activeGrantCount === 0 && remoteCredentialCount === 0"
          @click="emit('requestRevokeAll')"
        >
          Revoke all access
        </button>
      </div>
    </div>
  </section>
</template>
