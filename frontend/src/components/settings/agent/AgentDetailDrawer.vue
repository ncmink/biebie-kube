<script setup lang="ts">
import { ref, watch } from 'vue'
import EnvironmentBadge from '@/components/common/EnvironmentBadge.vue'
import { EnvironmentKind } from '@/types'
import AgentIcon from './AgentIcon.vue'
import {
  describeMcpTool,
  formatRelativeActivity,
  formatRemainingDuration,
  REMOTE_BEARER_DURATION_OPTIONS,
  type AgentAccessRow,
} from './agentAccessModel'

const props = defineProps<{
  row: AgentAccessRow | null
  allowNewGrants: boolean
  localHelperUsable: boolean
  remoteEndpointUrl: string
  localEndpointUrl: string
  revealedBearer: { publicationId: string; bearer: string } | null
}>()

const emit = defineEmits<{
  close: []
  copyLocalConfig: [grantId: string]
  copyText: [label: string, value: string]
  issueLocalCredential: [grantId: string]
  revokeLocalCredential: [grantId: string]
  issueRemoteCredential: [grantId: string, lifetimeMin: number]
  rotateRemoteCredential: [publicationId: string]
  revokeRemoteCredential: [publicationId: string]
  revokeGrant: [row: AgentAccessRow]
}>()

const showAdvanced = ref(false)
const newRemoteTtl = ref(240)

watch(
  () => props.row?.key,
  () => {
    showAdvanced.value = false
  },
)

function envKind(raw: string): EnvironmentKind {
  if (raw === EnvironmentKind.EnvironmentProduction) return EnvironmentKind.EnvironmentProduction
  if (raw === EnvironmentKind.EnvironmentStaging) return EnvironmentKind.EnvironmentStaging
  if (raw === EnvironmentKind.EnvironmentDevelopment) return EnvironmentKind.EnvironmentDevelopment
  return EnvironmentKind.EnvironmentUnknown
}
</script>

<template>
  <div
    v-if="row"
    class="fixed inset-0 z-[70] flex items-center justify-center bg-black/60 p-4"
    @click.self="emit('close')"
  >
    <div
      class="flex max-h-[86vh] w-full max-w-xl flex-col overflow-hidden rounded-2xl border border-line bg-surface-1 shadow-2xl"
      role="dialog"
      :aria-label="`${row.displayName} access details`"
    >
      <!-- Header -->
      <header class="flex items-start justify-between gap-3 border-b border-line bg-surface-2 px-5 py-4">
        <div class="flex min-w-0 items-center gap-3">
          <AgentIcon :kind="row.icon" size="md" />
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <h3 class="truncate text-sm font-semibold text-ink">{{ row.displayName }}</h3>
              <span
                class="rounded-md border px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wider"
                :class="
                  row.status === 'unresolved' || row.status === 'expired'
                    ? 'border-bad/40 bg-bad/15 text-bad'
                    : row.status === 'expiring' || row.status === 'no_credentials'
                      ? 'border-warn/40 bg-warn/15 text-warn'
                      : 'border-ok/40 bg-ok/15 text-ok'
                "
              >
                {{ row.statusLabel }}
              </span>
            </div>
            <p class="mt-0.5 text-xs text-ink-muted">
              User-assigned label · {{ formatRemainingDuration(row.effectiveRemainingSec) }} · {{ formatRelativeActivity(row.lastObservedAt) }}
            </p>
          </div>
        </div>
        <button
          type="button"
          class="rounded-lg border border-line px-2.5 py-1 text-xs text-ink-muted hover:text-ink"
          @click="emit('close')"
        >
          Close
        </button>
      </header>

      <!-- Scrollable body -->
      <div class="flex-1 space-y-4 overflow-y-auto px-5 py-4 text-xs">
        <!-- Unresolved orphan warning -->
        <div
          v-if="row.status === 'unresolved'"
          class="rounded-xl border border-bad/40 bg-bad/10 px-3.5 py-3 text-xs leading-relaxed text-ink"
        >
          <p class="font-semibold text-bad">Underlying grant is unavailable</p>
          <p class="mt-1 text-ink-muted">{{ row.unresolvedReason }}</p>
        </div>

        <!-- Scope & Permissions -->
        <section v-if="row.grant" class="space-y-3 rounded-xl border border-line bg-surface-2/60 p-3.5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">Cluster &amp; Scope</span>
            <div class="flex items-center gap-1.5">
              <span class="font-semibold text-ink">{{ row.clusterName }}</span>
              <EnvironmentBadge v-if="row.environment" :kind="envKind(row.environment)" />
            </div>
          </div>

          <div class="grid gap-2 sm:grid-cols-2">
            <div>
              <p class="text-[11px] text-ink-faint">Authorized namespaces</p>
              <div class="mt-1 flex flex-wrap gap-1">
                <span
                  v-if="row.allNamespaces"
                  class="rounded border border-warn/40 bg-warn/10 px-2 py-0.5 text-[11px] font-medium text-warn"
                >
                  All namespaces (opt-in)
                </span>
                <span
                  v-for="ns in row.namespaces"
                  :key="ns"
                  class="rounded border border-line bg-surface-3 px-2 py-0.5 font-mono text-[11px] text-ink"
                >
                  {{ ns }}
                </span>
              </div>
            </div>
            <div>
              <p class="text-[11px] text-ink-faint">Capabilities</p>
              <div class="mt-1 flex flex-wrap gap-1">
                <span
                  v-for="cap in row.capabilityLabels"
                  :key="cap"
                  class="rounded border border-line bg-surface-3 px-2 py-0.5 text-[11px] text-ink-muted"
                >
                  {{ cap }}
                </span>
              </div>
            </div>
          </div>

          <div>
            <p class="text-[11px] text-ink-faint">Resource permissions ({{ row.permissionTitles.length }})</p>
            <div class="mt-1 flex flex-wrap gap-1">
              <span
                v-for="title in row.permissionTitles"
                :key="title"
                class="rounded border border-line bg-surface-3 px-2 py-0.5 text-[11px] text-ink"
              >
                {{ title }}
              </span>
            </div>
          </div>

          <div>
            <p class="text-[11px] text-ink-faint">Allowed MCP actions</p>
            <div class="mt-1 flex flex-wrap gap-1.5">
              <span
                v-for="tool in row.tools"
                :key="tool"
                class="rounded border border-line bg-surface-3 px-2 py-0.5 text-[11px] text-ink-muted"
              >
                {{ describeMcpTool(tool).action }}
              </span>
            </div>
          </div>
        </section>

        <!-- Associated Credentials (Local vs Remote clearly separated) -->
        <section class="space-y-2.5">
          <h4 class="text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
            Associated credentials
          </h4>

          <!-- One-time revealed bearer banner -->
          <div
            v-if="revealedBearer && row.remotePublications.some((p) => p.id === revealedBearer?.publicationId)"
            class="rounded-xl border border-warn/50 bg-warn/10 p-3 space-y-2"
          >
            <div class="flex items-center justify-between gap-2">
              <p class="font-semibold text-ink">New remote bearer credential (shown once)</p>
              <button
                type="button"
                class="rounded-md bg-brand px-2.5 py-1 text-[11px] font-semibold text-surface-1 hover:bg-brand-strong"
                @click="emit('copyText', 'Remote bearer token', revealedBearer.bearer)"
              >
                Copy bearer
              </button>
            </div>
            <code class="block break-all rounded border border-line bg-surface-1 px-2.5 py-1.5 font-mono text-[11px] text-ink">
              {{ revealedBearer.bearer }}
            </code>
            <p class="text-[11px] text-ink-muted">
              Stored hashed at rest — Biebie Kube cannot display this secret again after closing.
            </p>
          </div>

          <!-- 1. Local bridge credential (shown only when actually issued) -->
          <div
            v-if="row.grant && row.hasLocalCredential"
            class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-line bg-surface-2/60 px-3.5 py-2.5"
          >
            <div>
              <p class="font-medium text-ink">Local stdio bridge credential</p>
              <p class="text-[11px] text-ink-muted">
                Bound to local OS socket · Expires with grant ({{ formatRemainingDuration(row.grant.remainingLifetimeS) }})
              </p>
            </div>
            <div class="flex items-center gap-1.5">
              <button
                type="button"
                class="rounded-lg border border-line px-2.5 py-1 text-[11px] text-ink hover:border-brand/50 disabled:opacity-40"
                :disabled="!localHelperUsable"
                @click="emit('copyLocalConfig', row.grant.id)"
              >
                Copy client config
              </button>
              <button
                v-if="row.remotePublications.length > 0"
                type="button"
                class="rounded-lg border border-line px-2 py-1 text-[11px] text-bad hover:border-bad/50"
                title="Revokes only this local stdio credential; remote HTTP bearer access remains active."
                @click="emit('revokeLocalCredential', row.grant.id)"
              >
                Revoke local
              </button>
            </div>
          </div>

          <!-- Explicit opt-in to issue a local stdio credential when grant is currently Remote-only -->
          <div
            v-else-if="row.grant && !row.hasLocalCredential"
            class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-dashed border-line bg-surface-2/30 px-3.5 py-2.5"
          >
            <div class="text-[11px] text-ink-muted">
              No local stdio credential issued for this grant.
            </div>
            <button
              type="button"
              class="rounded-lg border border-line px-2.5 py-1 text-[11px] font-medium text-ink hover:border-brand/50 disabled:cursor-not-allowed disabled:opacity-40"
              :disabled="!allowNewGrants || !localHelperUsable"
              :title="!allowNewGrants ? 'Enable Allow new grants to issue credentials' : !localHelperUsable ? 'Local helper binary is unavailable' : 'Explicitly issue a local stdio credential alongside this grant'"
              @click="emit('issueLocalCredential', row.grant.id)"
            >
              Issue local credential
            </button>
          </div>

          <!-- 2. Remote HTTP bearer credentials -->
          <div
            v-for="pub in row.remotePublications"
            :key="pub.id"
            class="space-y-2 rounded-xl border border-line bg-surface-2/60 px-3.5 py-2.5"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div>
                <p class="font-medium text-ink">Remote Streamable HTTP bearer</p>
                <p class="text-[11px] text-ink-muted">
                  {{ formatRemainingDuration(pub.remainingTtlSec) }}
                  <span v-if="pub.rotatedAt"> · rotated {{ formatRelativeActivity(String(pub.rotatedAt)) }}</span>
                  <span v-if="pub.lastAccessAt"> · last used {{ formatRelativeActivity(String(pub.lastAccessAt)) }}</span>
                </p>
              </div>
              <div class="flex items-center gap-1.5">
                <button
                  v-if="remoteEndpointUrl"
                  type="button"
                  class="rounded-lg border border-line px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
                  @click="emit('copyText', 'Remote endpoint', remoteEndpointUrl)"
                >
                  Copy endpoint
                </button>
                <button
                  v-if="row.grant"
                  type="button"
                  class="rounded-lg border border-line px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
                  @click="emit('rotateRemoteCredential', pub.id)"
                >
                  Rotate
                </button>
                <button
                  type="button"
                  class="rounded-lg border border-line px-2 py-1 text-[11px] text-bad hover:border-bad/50"
                  :title="row.hasLocalCredential ? 'Revokes only this remote bearer; local stdio access remains active.' : 'Revokes this remote bearer credential.'"
                  @click="emit('revokeRemoteCredential', pub.id)"
                >
                  Revoke bearer
                </button>
              </div>
            </div>
          </div>

          <!-- Add remote bearer to an existing local-only grant -->
          <div
            v-if="row.grant && row.remotePublications.length === 0"
            class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-dashed border-line bg-surface-2/30 px-3.5 py-2.5"
          >
            <div class="text-[11px] text-ink-muted">
              No remote HTTP credential issued for this grant.
            </div>
            <div class="flex items-center gap-1.5">
              <select
                v-model.number="newRemoteTtl"
                class="rounded-lg border border-line bg-surface-2 px-2 py-1 text-[11px] text-ink"
                aria-label="Remote credential duration"
              >
                <option v-for="opt in REMOTE_BEARER_DURATION_OPTIONS" :key="opt.minutes" :value="opt.minutes">
                  {{ opt.shortLabel }}
                </option>
              </select>
              <button
                type="button"
                class="rounded-lg border border-line px-2.5 py-1 text-[11px] font-medium text-ink hover:border-brand/50 disabled:cursor-not-allowed disabled:opacity-40"
                :disabled="!allowNewGrants"
                :title="!allowNewGrants ? 'Enable Allow new grants to issue credentials' : 'Explicitly issue a remote HTTP bearer credential for this grant'"
                @click="emit('issueRemoteCredential', row.grant.id, newRemoteTtl)"
              >
                Issue remote bearer
              </button>
            </div>
          </div>
        </section>

        <!-- Collapsible Advanced Details (Grant ID, Publication IDs, Epoch) -->
        <section class="rounded-xl border border-line bg-surface-2/40">
          <button
            type="button"
            class="flex w-full items-center justify-between px-3.5 py-2 text-left text-[11px] font-medium text-ink-muted hover:text-ink"
            @click="showAdvanced = !showAdvanced"
          >
            <span>Advanced details (internal identifiers)</span>
            <span class="text-ink-faint">{{ showAdvanced ? '▾' : '▸' }}</span>
          </button>
          <div v-if="showAdvanced" class="space-y-1.5 border-t border-line px-3.5 py-2.5 font-mono text-[11px] text-ink-muted">
            <div class="flex items-center justify-between gap-2">
              <span class="text-ink-faint">Grant ID:</span>
              <div class="flex items-center gap-1.5">
                <span class="text-ink">{{ row.grantId }}</span>
                <button
                  type="button"
                  class="rounded border border-line px-1.5 py-0.5 font-sans text-[10px] hover:text-ink"
                  @click="emit('copyText', 'Grant ID', row.grantId)"
                >
                  Copy
                </button>
              </div>
            </div>
            <div v-if="row.grant?.contractVersion" class="flex items-center justify-between gap-2">
              <span class="text-ink-faint">Grant contract:</span>
              <span>v{{ row.grant.contractVersion }}</span>
            </div>
            <div v-if="row.grant?.sessionEpoch" class="flex items-center justify-between gap-2">
              <span class="text-ink-faint">Cluster session epoch:</span>
              <span class="truncate max-w-[14rem]">{{ row.grant.sessionEpoch }}</span>
            </div>
            <div
              v-for="pub in row.remotePublications"
              :key="pub.id"
              class="flex items-center justify-between gap-2"
            >
              <span class="text-ink-faint">Publication ID:</span>
              <div class="flex items-center gap-1.5">
                <span class="text-ink">{{ pub.id }}</span>
                <button
                  type="button"
                  class="rounded border border-line px-1.5 py-0.5 font-sans text-[10px] hover:text-ink"
                  @click="emit('copyText', 'Publication ID', pub.id)"
                >
                  Copy
                </button>
              </div>
            </div>
            <div v-if="localEndpointUrl && row.remotePublications.length > 0" class="flex items-center justify-between gap-2">
              <span class="text-ink-faint">Loopback origin:</span>
              <span>{{ localEndpointUrl }}</span>
            </div>
          </div>
        </section>
      </div>

      <!-- Footer: clear distinction between revoking a credential vs revoking the grant -->
      <footer class="flex flex-wrap items-center justify-between gap-2 border-t border-line bg-surface-2 px-5 py-3">
        <span class="text-[11px] text-ink-faint">
          <template v-if="row.grant && row.hasLocalCredential && row.remotePublications.length > 0">
            Revoking the grant ends both local stdio and {{ row.remotePublications.length }} remote credential(s).
          </template>
          <template v-else-if="row.grant && row.remotePublications.length > 0">
            Revoking the grant immediately invalidates {{ row.remotePublications.length }} bound remote HTTP credential(s).
          </template>
          <template v-else-if="row.grant && row.hasLocalCredential">
            Revoking the grant immediately invalidates its local helper token.
          </template>
          <template v-else-if="row.grant">
            Removes this authorization grant.
          </template>
          <template v-else>
            Removes this orphaned remote credential record.
          </template>
        </span>
        <button
          type="button"
          class="rounded-lg bg-bad px-3 py-1.5 text-xs font-semibold text-white hover:opacity-90"
          @click="emit('revokeGrant', row)"
        >
          {{ row.grant ? 'Revoke grant & access' : 'Remove credential' }}
        </button>
      </footer>
    </div>
  </div>
</template>
