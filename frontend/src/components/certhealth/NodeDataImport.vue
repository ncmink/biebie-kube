<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Clipboard } from '@wailsio/runtime'

import { api, message } from '@/api'
import { CertImportKind } from '@/types'
import type { CertCommand, NodeCertSummary } from '@/types'

const props = defineProps<{
  clusterId: string
  nodes: NodeCertSummary[]
  hasImports: boolean
  commands: CertCommand[]
  distribution: string
}>()
const emit = defineEmits<{ imported: [] }>()

const open = ref(false)
const userToggled = ref(false)
const text = ref('')
const nodeName = ref('')
const nodeRequired = ref(false)
const busy = ref(false)
const error = ref('')
const notice = ref('')
const copiedKey = ref('')

const uncheckedCount = computed(
  () => props.nodes.filter((n) => n.coverage === 'unchecked' || n.coverage === 'stale').length,
)

// Open the panel when nodes are still unchecked so the next step is obvious.
watch(
  uncheckedCount,
  (count) => {
    if (count > 0 && !userToggled.value) open.value = true
  },
  { immediate: true },
)

function toggle() {
  userToggled.value = true
  open.value = !open.value
}

const detectedHint = computed(() => {
  const raw = text.value.trim()
  if (!raw) return ''
  const lower = raw.toLowerCase()
  if (lower.includes('notafter=')) {
    const match = raw.match(/system:node:([^\s,/]+)/i)
    return match ? `Detected: kubelet cert for node ${match[1]}` : 'Detected: openssl output without a node name — choose the node'
  }
  if (lower.includes('externally managed') || lower.includes('admin.conf')) {
    return 'Detected: kubeadm check-expiration — choose the control-plane node it ran on'
  }
  if (lower.includes('rotatecertificates') || lower.includes('servertlsbootstrap')) {
    return 'Detected: kubelet rotation config — choose the node'
  }
  if (/\.crt\b/i.test(raw) && (/ certificate .+ at /i.test(raw) || lower.includes('residual time'))) {
    const tool = lower.includes('k3s') ? 'k3s' : lower.includes('rke2') ? 'RKE2' : 'RKE2/k3s'
    const match = raw.match(/system:node:([^\s,/(]+)/i)
    return match ? `Detected: ${tool} certificate check for node ${match[1]}` : `Detected: ${tool} certificate check`
  }
  return 'Unrecognized — paste the output of one of the commands above'
})

async function copyCmd(cmd: CertCommand) {
  try {
    await Clipboard.SetText(cmd.command)
    copiedKey.value = cmd.id
    setTimeout(() => {
      if (copiedKey.value === cmd.id) copiedKey.value = ''
    }, 1500)
  } catch {
    // Clipboard unavailable; user can still select the command text.
  }
}

async function submit() {
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    const result = await api.importCertificateNodeData(props.clusterId, {
      nodeName: nodeName.value,
      kind: CertImportKind.CertImportAuto,
      text: text.value,
    })
    if (result?.nodeRequired) {
      nodeRequired.value = true
      error.value = result.issues?.[0]?.message ?? 'Choose the node this output came from.'
      return
    }
    nodeRequired.value = false
    const shown = props.nodes.find((n) => n.nodeName === result?.nodeName)
    notice.value = `Saved ${result?.recordsAdded ?? 0} record(s) for ${shown?.displayName || result?.nodeName}.`
    text.value = ''
    nodeName.value = ''
    emit('imported')
  } catch (err) {
    error.value = message(err)
  } finally {
    busy.value = false
  }
}

async function clearAll() {
  busy.value = true
  error.value = ''
  try {
    await api.clearCertificateNodeImport(props.clusterId, '')
    emit('imported')
  } catch (err) {
    error.value = message(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="contents">
    <div class="flex items-center gap-2">
      <button
        type="button"
        class="rounded-lg bg-brand px-2.5 py-1 text-xs font-semibold text-surface-1 hover:bg-brand-strong"
        @click="toggle"
      >
        {{ open ? 'Hide paste area' : 'Paste command output' }}
      </button>
      <button
        v-if="hasImports"
        type="button"
        class="rounded-lg border border-line px-2.5 py-1 text-xs text-ink-muted hover:text-ink"
        :disabled="busy"
        title="Clear all pasted import data for this cluster"
        @click="clearAll"
      >
        Clear pasted data
      </button>
      <span v-if="notice" class="text-xs text-ok">{{ notice }}</span>
    </div>

    <div v-if="open" class="mt-3 w-full rounded-xl border border-line bg-surface-2 p-4 text-xs">
      <p class="leading-relaxed text-ink">
        Biebie Kube does not connect to nodes. Run a command on the node yourself, then paste the output here.
        <span class="text-ink-muted">
          {{ uncheckedCount }} node(s) still have no current data — see the coverage table above.
        </span>
      </p>

      <div class="mt-3 grid gap-3" :class="commands.length > 1 ? 'lg:grid-cols-2' : ''">
        <div
          v-for="(cmd, i) in commands"
          :key="cmd.id"
          class="rounded-lg border bg-surface-1 p-3"
          :class="i === 0 ? 'border-brand/50' : 'border-line'"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="font-semibold text-ink">{{ cmd.title }} · {{ cmd.scope }}</span>
            <button
              type="button"
              class="rounded border border-line px-2 py-0.5 text-[11px] text-ink-muted hover:text-ink"
              @click="copyCmd(cmd)"
            >
              {{ copiedKey === cmd.id ? 'Copied' : 'Copy' }}
            </button>
          </div>
          <p v-if="cmd.note" class="mt-1 text-[11px] leading-relaxed text-ink-muted">{{ cmd.note }}</p>
          <pre class="mt-2 overflow-x-auto rounded bg-surface-0 p-2 font-mono text-[11px] text-ink select-all">{{ cmd.command }}</pre>
        </div>
      </div>

      <label class="mt-3 block">
        <span class="text-ink-faint">Node this output came from</span>
        <select
          v-model="nodeName"
          class="mt-1 w-full max-w-sm rounded-lg border bg-surface-1 px-2 py-1.5 font-mono text-ink"
          :class="nodeRequired && !nodeName ? 'border-warn' : 'border-line'"
        >
          <option value="">Read from the output (certificate subject or prompt)</option>
          <option v-for="n in nodes" :key="n.nodeName" :value="n.nodeName">
            {{ n.displayName || n.nodeName }} · {{ n.role === 'control-plane' ? 'control plane' : 'worker' }} · {{ n.coverage }}
          </option>
        </select>
        <span class="mt-0.5 block text-[11px] text-ink-faint">
          Required for kubeadm and plain openssl output, which do not name the host.
        </span>
      </label>

      <label class="mt-3 block">
        <span class="text-ink-faint">Paste terminal output here (prompt lines and warnings are OK; never paste private keys)</span>
        <textarea
          v-model="text"
          rows="6"
          placeholder="Paste the command output…"
          class="mt-1 w-full rounded-lg border border-line bg-surface-1 px-2.5 py-2 font-mono text-[11px] text-ink"
        />
      </label>

      <p v-if="detectedHint" class="mt-1.5 text-[11px] text-ink-muted">{{ detectedHint }}</p>
      <p v-if="error" class="mt-2 rounded-lg border px-2.5 py-1.5" :class="nodeRequired ? 'border-warn/40 bg-warn/10 text-warn' : 'border-bad/40 bg-bad/10 text-bad'">
        {{ error }}
      </p>

      <div class="mt-3 flex gap-2">
        <button
          type="button"
          class="rounded-lg bg-brand px-3 py-1.5 text-xs font-semibold text-surface-1 hover:bg-brand-strong disabled:opacity-40"
          :disabled="busy || !text.trim()"
          @click="submit"
        >
          Save pasted output
        </button>
        <button type="button" class="rounded-lg border border-line px-3 py-1.5 text-xs text-ink-muted hover:text-ink" @click="toggle">
          Close
        </button>
      </div>
    </div>
  </div>
</template>
