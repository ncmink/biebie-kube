<script setup lang="ts">
import { reactive, ref, watch } from 'vue'

import { api, message } from '@/api'
import type { CertHealthSettings, CertProvider } from '@/types'
import { KubeDistribution } from '@/types'

const props = defineProps<{ clusterId: string; provider: CertProvider; settings: CertHealthSettings }>()
const emit = defineEmits<{ saved: [] }>()

const labels: Record<string, string> = {
  kubeadm: 'kubeadm',
  rke2: 'RKE2',
  k3s: 'k3s',
  eks: 'Amazon EKS',
  aks: 'Azure AKS',
  gke: 'Google GKE',
  unknown: 'Unknown',
}
const options = ['', 'kubeadm', 'rke2', 'k3s', 'eks', 'aks', 'gke']

const form = reactive({ override: '', namespace: '', service: '', port: '', scheme: 'http' })
const editing = ref(false)
const busy = ref(false)
const error = ref('')

watch(
  () => props.settings,
  (s) => {
    form.override = s?.providerOverride ?? ''
    form.namespace = s?.prometheus?.namespace ?? ''
    form.service = s?.prometheus?.service ?? ''
    form.port = s?.prometheus?.port ?? ''
    form.scheme = s?.prometheus?.scheme || 'http'
  },
  { immediate: true },
)

async function save() {
  busy.value = true
  error.value = ''
  try {
    await api.setCertificateHealthSettings(props.clusterId, {
      providerOverride: (form.override || '') as KubeDistribution,
      prometheus: form.namespace || form.service
        ? { namespace: form.namespace, service: form.service, port: form.port, scheme: form.scheme }
        : null,
    })
    editing.value = false
    emit('saved')
  } catch (err) {
    error.value = message(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="rounded-xl border border-line bg-surface-2 px-4 py-3 text-xs">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
      <span class="text-ink-faint">Provider</span>
      <span class="font-semibold text-ink">{{ labels[provider.distribution] ?? provider.distribution }}</span>
      <span v-if="provider.overridden" class="rounded bg-brand/15 px-1.5 py-0.5 text-[10px] font-semibold text-brand">
        Manual override (detected {{ labels[provider.detected] ?? provider.detected }})
      </span>
      <span v-if="provider.managedControlPlane" class="text-ink-muted">· control plane managed by the provider</span>
      <span v-if="provider.renewalWindowDays" class="text-ink-muted">· renews within {{ provider.renewalWindowDays }} days of expiry on restart</span>
      <button type="button" class="ml-auto rounded border border-line px-2 py-0.5 text-[11px] text-ink-muted hover:text-ink" @click="editing = !editing">
        {{ editing ? 'Cancel' : 'Settings' }}
      </button>
    </div>
    <p v-if="provider.signals?.length" class="mt-1 text-[11px] text-ink-muted">Detected from: {{ provider.signals.join(' · ') }}</p>
    <p v-if="provider.renewalWindowNote" class="mt-0.5 text-[11px] text-ink-muted">{{ provider.renewalWindowNote }}</p>

    <div v-if="editing" class="mt-3 grid gap-3 border-t border-line pt-3 md:grid-cols-2">
      <label class="block">
        <span class="text-ink-faint">Provider override</span>
        <select v-model="form.override" class="mt-1 w-full rounded-lg border border-line bg-surface-1 px-2 py-1.5 text-ink">
          <option v-for="o in options" :key="o" :value="o">{{ o ? labels[o] : `Auto-detect (${labels[provider.detected] ?? provider.detected})` }}</option>
        </select>
      </label>
      <div>
        <span class="text-ink-faint">Prometheus (optional, read through the API server service proxy)</span>
        <div class="mt-1 grid grid-cols-4 gap-1.5">
          <input v-model="form.namespace" placeholder="namespace" class="col-span-1 rounded-lg border border-line bg-surface-1 px-2 py-1.5 font-mono text-ink" />
          <input v-model="form.service" placeholder="service" class="col-span-1 rounded-lg border border-line bg-surface-1 px-2 py-1.5 font-mono text-ink" />
          <input v-model="form.port" placeholder="port" class="col-span-1 rounded-lg border border-line bg-surface-1 px-2 py-1.5 font-mono text-ink" />
          <select v-model="form.scheme" class="col-span-1 rounded-lg border border-line bg-surface-1 px-2 py-1.5 text-ink">
            <option value="http">http</option>
            <option value="https">https</option>
          </select>
        </div>
        <p class="mt-1 text-[11px] text-ink-faint">Needs get on services/proxy for that one service. Leave empty to turn off.</p>
      </div>
      <div class="md:col-span-2 flex items-center gap-2">
        <button
          type="button"
          class="rounded-lg bg-brand px-3 py-1.5 text-xs font-semibold text-surface-1 hover:bg-brand-strong disabled:opacity-40"
          :disabled="busy"
          @click="save"
        >
          Save settings
        </button>
        <span v-if="error" class="text-bad">{{ error }}</span>
      </div>
    </div>
  </div>
</template>
