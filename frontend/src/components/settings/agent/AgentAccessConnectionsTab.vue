<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  McpRemoteTransportState,
  type McpOverview,
  type McpRemoteSettings,
  type McpRemoteTransportOverview,
} from '@bindings/biebie-kube/internal/domain'

const props = defineProps<{
  overview: McpOverview | null
  remoteOverview: McpRemoteTransportOverview | null
  remoteSettings: McpRemoteSettings
}>()

const emit = defineEmits<{
  toggleRemoteListener: [enabled: boolean]
  saveHostname: [hostname: string]
  copyText: [label: string, text: string]
  openTunnelGuide: []
}>()

const editingHost = ref(false)
const hostDraft = ref('')
const showLocalAdvanced = ref(false)
const showRemoteAdvanced = ref(false)

watch(
  () => props.remoteSettings.publicHttpsHost,
  (val) => {
    if (!editingHost.value) {
      hostDraft.value = val ?? ''
    }
  },
  { immediate: true },
)

function startEditHost() {
  hostDraft.value = props.remoteSettings.publicHttpsHost ?? ''
  editingHost.value = true
}

function normalizeHostInput(raw: string): string {
  let clean = raw.trim()
  clean = clean.replace(/^https?:\/\//i, '')
  clean = clean.replace(/\/mcp\/?$/i, '')
  clean = clean.replace(/\/+$/, '')
  return clean
}

function commitHost() {
  const cleaned = normalizeHostInput(hostDraft.value)
  hostDraft.value = cleaned
  editingHost.value = false
  emit('saveHostname', cleaned)
}

const listenerStatus = computed(() => {
  const st = props.remoteOverview?.state
  if (st === McpRemoteTransportState.McpRemoteListening) {
    return { label: 'Listening on loopback', dot: 'bg-ok', tone: 'text-ok' }
  }
  if (st === McpRemoteTransportState.McpRemoteFailed) {
    return { label: 'Listener failed', dot: 'bg-bad', tone: 'text-bad' }
  }
  if (st === McpRemoteTransportState.McpRemoteDisabled) {
    return { label: 'Disabled', dot: 'bg-ink-faint', tone: 'text-ink-muted' }
  }
  return { label: 'Stopped', dot: 'bg-ink-faint', tone: 'text-ink-muted' }
})

const localStatus = computed(() => {
  if (!props.overview) {
    return { label: 'Checking…', dot: 'bg-ink-faint', tone: 'text-ink-muted' }
  }
  if (!props.overview.helperAvailable) {
    return {
      label: props.overview.helperPath ? 'Helper unusable' : 'Helper not found',
      dot: 'bg-bad',
      tone: 'text-bad',
    }
  }
  return {
    label: props.overview.bridgeAddress ? 'Bridge ready' : 'Helper available',
    dot: 'bg-ok',
    tone: 'text-ok',
  }
})
</script>

<template>
  <div class="space-y-4 text-xs">
    <!-- SECTION 1: LOCAL CONNECTION -->
    <section class="rounded-xl border border-line bg-surface-2/60">
      <div class="flex flex-wrap items-start justify-between gap-3 px-4 py-3.5">
        <div class="space-y-1">
          <div class="flex items-center gap-2">
            <h3 class="text-sm font-semibold text-ink">Local MCP</h3>
            <span class="inline-flex items-center gap-1.5 rounded-md border border-line bg-surface-3 px-2 py-0.5 text-[11px]">
              <span class="size-1.5 rounded-full" :class="localStatus.dot" />
              <span :class="localStatus.tone">{{ localStatus.label }}</span>
            </span>
          </div>
          <p class="text-xs text-ink-muted">
            Desktop agents (Cursor, Claude Code, Codex, Gemini CLI) launch the local helper over <code class="font-mono text-ink">stdio</code> and talk to Biebie Kube's local IPC socket.
          </p>
          <p v-if="overview?.helperProblem" class="text-[11px] text-bad">
            {{ overview.helperProblem }}
          </p>
        </div>

        <div class="text-right text-[11px] text-ink-muted">
          <div>Helper: <strong class="text-ink">{{ overview?.helperAvailable ? 'Ready' : 'Unavailable' }}</strong></div>
          <div>Transport: <span class="font-mono text-ink">stdio → local IPC</span></div>
        </div>
      </div>

      <!-- Collapsible Local Advanced Diagnostics -->
      <div class="border-t border-line/70">
        <button
          type="button"
          class="flex w-full items-center justify-between px-4 py-2 text-left text-[11px] font-medium text-ink-muted hover:text-ink"
          @click="showLocalAdvanced = !showLocalAdvanced"
        >
          <span>Advanced diagnostics</span>
          <span class="text-ink-faint">{{ showLocalAdvanced ? '▾' : '▸' }}</span>
        </button>
        <div
          v-if="showLocalAdvanced"
          class="space-y-1.5 border-t border-line/60 bg-surface-2/40 px-4 py-3 font-mono text-[11px] text-ink-muted"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-ink-faint">Helper executable:</span>
            <span class="break-all text-ink">{{ overview?.helperPath || 'Not located' }}</span>
          </div>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-ink-faint">Bridge socket / pipe:</span>
            <span class="break-all text-ink">{{ overview?.bridgeAddress || 'Not bound' }}</span>
          </div>
          <div v-if="overview?.helperSearched?.length" class="pt-1">
            <span class="block text-ink-faint">Searched locations:</span>
            <ul class="mt-0.5 space-y-0.5 text-[10px]">
              <li v-for="p in overview.helperSearched" :key="p" class="break-all">{{ p }}</li>
            </ul>
          </div>
        </div>
      </div>
    </section>

    <!-- SECTION 2: REMOTE CONNECTION -->
    <section class="rounded-xl border border-line bg-surface-2/60">
      <div class="space-y-3.5 px-4 py-3.5">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="space-y-1">
            <div class="flex items-center gap-2">
              <h3 class="text-sm font-semibold text-ink">Remote MCP</h3>
              <span class="inline-flex items-center gap-1.5 rounded-md border border-line bg-surface-3 px-2 py-0.5 text-[11px]">
                <span class="size-1.5 rounded-full" :class="listenerStatus.dot" />
                <span :class="listenerStatus.tone">{{ listenerStatus.label }}</span>
              </span>
            </div>
            <p class="text-xs text-ink-muted">
              Optional loopback Streamable HTTP server for cloud agents through a user-owned HTTPS tunnel. Local listener status does not imply external internet reachability.
            </p>
            <p v-if="remoteOverview?.problem" class="text-[11px] text-bad">
              Listener error: {{ remoteOverview.problem }}
            </p>
          </div>

          <div class="flex items-center gap-2">
            <button
              type="button"
              class="rounded-lg border border-line px-2.5 py-1.5 text-xs font-medium text-ink hover:border-line-strong"
              @click="emit('openTunnelGuide')"
            >
              Tunnel setup
            </button>
            <label class="inline-flex cursor-pointer items-center gap-2 rounded-lg border border-line bg-surface-3 px-3 py-1.5 text-xs font-medium text-ink">
              <input
                type="checkbox"
                class="rounded accent-brand"
                :checked="remoteSettings.httpEnabled"
                @change="emit('toggleRemoteListener', ($event.target as HTMLInputElement).checked)"
              />
              <span>{{ remoteSettings.httpEnabled ? 'Listener enabled' : 'Enable listener' }}</span>
            </label>
          </div>
        </div>

        <!-- Public HTTPS endpoint row -->
        <div class="rounded-lg border border-line bg-surface-1/60 px-3.5 py-2.5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="min-w-0 flex-1">
              <p class="text-[10px] font-semibold uppercase tracking-wider text-ink-faint">
                Public HTTPS endpoint (user-owned tunnel)
              </p>
              <template v-if="!editingHost">
                <p v-if="remoteOverview?.publicEndpoint" class="mt-0.5 truncate font-mono text-xs text-ink">
                  {{ remoteOverview.publicEndpoint }}
                </p>
                <p v-else class="mt-0.5 text-xs text-ink-muted">
                  Not configured — set your tunnel hostname (for example <code class="font-mono">kube-mcp.biebie.net</code>)
                </p>
              </template>
              <div v-else class="mt-1.5 flex flex-wrap items-center gap-2">
                <input
                  v-model="hostDraft"
                  class="min-w-[14rem] flex-1 rounded-lg border border-line bg-surface-2 px-2.5 py-1 font-mono text-xs text-ink outline-none focus:border-brand"
                  placeholder="kube-mcp.biebie.net"
                  @keydown.enter.prevent="commitHost"
                />
                <button
                  type="button"
                  class="rounded-md bg-brand px-2.5 py-1 text-[11px] font-semibold text-surface-1 hover:bg-brand-strong"
                  @click="commitHost"
                >
                  Save
                </button>
                <button
                  type="button"
                  class="rounded-md border border-line px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
                  @click="editingHost = false"
                >
                  Cancel
                </button>
              </div>
            </div>

            <div v-if="!editingHost" class="flex shrink-0 items-center gap-1.5">
              <button
                v-if="remoteOverview?.publicEndpoint"
                type="button"
                class="rounded-md border border-line px-2.5 py-1 text-[11px] text-ink hover:border-brand/50"
                @click="emit('copyText', 'Public endpoint', remoteOverview.publicEndpoint)"
              >
                Copy endpoint
              </button>
              <button
                type="button"
                class="rounded-md border border-line px-2.5 py-1 text-[11px] text-ink-muted hover:text-ink"
                @click="startEditHost"
              >
                {{ remoteOverview?.publicEndpoint ? 'Edit hostname' : 'Set hostname' }}
              </button>
            </div>
          </div>

          <p class="mt-1.5 text-[11px] text-ink-faint">
            External reachability is not probed automatically by Biebie Kube; verify tunnel status in Tobiro or your tunnel provider.
          </p>
        </div>
      </div>

      <!-- Collapsible Remote Advanced Diagnostics -->
      <div class="border-t border-line/70">
        <button
          type="button"
          class="flex w-full items-center justify-between px-4 py-2 text-left text-[11px] font-medium text-ink-muted hover:text-ink"
          @click="showRemoteAdvanced = !showRemoteAdvanced"
        >
          <span>Advanced settings &amp; diagnostics</span>
          <span class="text-ink-faint">{{ showRemoteAdvanced ? '▾' : '▸' }}</span>
        </button>
        <div
          v-if="showRemoteAdvanced"
          class="space-y-1.5 border-t border-line/60 bg-surface-2/40 px-4 py-3 font-mono text-[11px] text-ink-muted"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="text-ink-faint">Loopback bind address:</span>
            <span class="text-ink">{{ remoteOverview?.listenHost || '127.0.0.1' }}:{{ remoteOverview?.listenPort || 17890 }}</span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-ink-faint">Local HTTP endpoint:</span>
            <div class="flex items-center gap-1.5">
              <span class="text-ink">{{ remoteOverview?.localEndpoint || 'http://127.0.0.1:17890/mcp' }}</span>
              <button
                type="button"
                class="rounded border border-line px-1.5 py-0.5 font-sans text-[10px] hover:text-ink"
                @click="emit('copyText', 'Local endpoint', remoteOverview?.localEndpoint || 'http://127.0.0.1:17890/mcp')"
              >
                Copy
              </button>
            </div>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-ink-faint">Protocol &amp; caching:</span>
            <span class="text-ink">MCP Streamable HTTP (stateless) · Cache-Control: no-store</span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <span class="text-ink-faint">Allowed Host headers:</span>
            <span class="text-ink">
              127.0.0.1, localhost{{ remoteSettings.publicHttpsHost ? `, ${remoteSettings.publicHttpsHost}` : '' }}
            </span>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
