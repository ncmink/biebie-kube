<script setup lang="ts">
import { computed, ref } from 'vue'
import { copyToClipboard } from '@/api'
import { useUIStore } from '@/stores/ui'

const props = defineProps<{
  open: boolean
  listenHost: string
  listenPort: number
  publicHttpsHost?: string
}>()

const emit = defineEmits<{ close: [] }>()

const ui = useUIStore()
const tab = ref<'tobiro' | 'manual'>('tobiro')

const originUrl = computed(() => `http://${props.listenHost || '127.0.0.1'}:${props.listenPort || 17890}`)
const examplePublicUrl = computed(() =>
  props.publicHttpsHost?.trim()
    ? `https://${props.publicHttpsHost.trim()}/mcp`
    : 'https://kube-mcp.biebie.net/mcp',
)

async function copyField(label: string, text: string) {
  if (!(await copyToClipboard(text))) {
    ui.say('Could not copy to clipboard.', 'bad')
    return
  }
  ui.say(`${label} copied.`, 'ok')
}
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-[70] flex items-center justify-center bg-black/60 p-4"
    @click.self="emit('close')"
  >
    <div
      class="flex max-h-[86vh] w-full max-w-xl flex-col overflow-hidden rounded-2xl border border-line bg-surface-1 shadow-2xl"
      role="dialog"
      aria-label="Remote MCP Tunnel Setup"
    >
      <header class="flex items-center justify-between border-b border-line bg-surface-2 px-5 py-3.5">
        <div>
          <h3 class="text-sm font-semibold text-ink">Tunnel setup for Remote MCP</h3>
          <p class="mt-0.5 text-xs text-ink-muted">
            Expose Biebie Kube's loopback listener over your own HTTPS hostname.
          </p>
        </div>
        <button
          type="button"
          class="rounded-lg border border-line px-2.5 py-1 text-xs text-ink-muted hover:text-ink"
          @click="emit('close')"
        >
          Close
        </button>
      </header>

      <div class="flex border-b border-line bg-surface-2/50 px-5 pt-2 gap-2 text-xs">
        <button
          type="button"
          class="border-b-2 px-3 py-1.5 font-medium transition-colors"
          :class="tab === 'tobiro' ? 'border-brand text-brand' : 'border-transparent text-ink-muted hover:text-ink'"
          @click="tab = 'tobiro'"
        >
          Publish with Tobiro
        </button>
        <button
          type="button"
          class="border-b-2 px-3 py-1.5 font-medium transition-colors"
          :class="tab === 'manual' ? 'border-brand text-brand' : 'border-transparent text-ink-muted hover:text-ink'"
          @click="tab = 'manual'"
        >
          External tunnel CLI
        </button>
      </div>

      <div class="flex-1 space-y-4 overflow-y-auto px-5 py-4 text-xs">
        <template v-if="tab === 'tobiro'">
          <p class="leading-relaxed text-ink-muted">
            Configure your tunnel and DNS route in
            <a
              class="text-brand underline"
              href="https://dash.cloudflare.com/"
              target="_blank"
              rel="noopener noreferrer"
            >
              Cloudflare Dashboard
            </a>
            first. Tobiro runs <code class="font-mono text-ink">cloudflared</code> locally; Biebie Kube never passes bearer tokens or kubeconfigs to Tobiro.
          </p>

          <dl class="divide-y divide-line rounded-xl border border-line bg-surface-2/60">
            <div class="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div>
                <dt class="text-[11px] text-ink-faint">Service name</dt>
                <dd class="font-medium text-ink">Biebie Kube MCP</dd>
              </div>
              <button
                type="button"
                class="rounded border border-line px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
                @click="copyField('Service name', 'Biebie Kube MCP')"
              >
                Copy
              </button>
            </div>
            <div class="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div>
                <dt class="text-[11px] text-ink-faint">Local origin</dt>
                <dd class="font-mono text-ink">{{ originUrl }}</dd>
              </div>
              <button
                type="button"
                class="rounded border border-line px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
                @click="copyField('Origin URL', originUrl)"
              >
                Copy
              </button>
            </div>
            <div class="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div>
                <dt class="text-[11px] text-ink-faint">MCP path</dt>
                <dd class="font-mono text-ink">/mcp</dd>
              </div>
              <button
                type="button"
                class="rounded border border-line px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
                @click="copyField('Path', '/mcp')"
              >
                Copy
              </button>
            </div>
            <div class="flex items-center justify-between gap-3 px-3.5 py-2.5">
              <div>
                <dt class="text-[11px] text-ink-faint">Public endpoint</dt>
                <dd class="font-mono text-ink">{{ examplePublicUrl }}</dd>
              </div>
              <button
                type="button"
                class="rounded border border-line px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
                @click="copyField('Public endpoint', examplePublicUrl)"
              >
                Copy
              </button>
            </div>
          </dl>

          <ol class="list-decimal space-y-1.5 pl-4 text-ink-muted">
            <li>Save your public HTTPS hostname in the <strong class="text-ink">Connections</strong> tab so Biebie Kube permits its <code class="font-mono">Host</code> header.</li>
            <li>In <strong class="text-ink">Tobiro → Published Services</strong>, add the service above and start the connector.</li>
            <li>In your remote AI client, enter <code class="font-mono text-ink">{{ examplePublicUrl }}</code> and the <code class="font-mono text-ink">rmcp_…</code> bearer credential issued in Biebie Kube.</li>
          </ol>
        </template>

        <template v-else>
          <p class="leading-relaxed text-ink-muted">
            Any user-operated HTTPS reverse tunnel that forwards to <code class="font-mono text-ink">{{ originUrl }}</code> works without Tobiro installed.
          </p>

          <div class="space-y-2 rounded-xl border border-line bg-surface-2/60 p-3.5">
            <p class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
              Requirements
            </p>
            <ul class="list-disc space-y-1 pl-4 text-ink-muted">
              <li>Terminate TLS on a hostname you control and forward traffic to <code class="font-mono text-ink">{{ originUrl }}/mcp</code>.</li>
              <li>Register that exact hostname under <strong class="text-ink">Public HTTPS endpoint</strong> in Connections — unrecognized <code class="font-mono">Host</code> headers are rejected with HTTP 400.</li>
              <li>Do not expose other local ports on the same route, and never embed bearer tokens in URLs.</li>
            </ul>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>
