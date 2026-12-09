<script setup lang="ts">
import EnvironmentBadge from '@/components/common/EnvironmentBadge.vue'
import { EnvironmentKind } from '@/types'
import AgentIcon from './AgentIcon.vue'
import {
  formatRelativeActivity,
  formatRemainingDuration,
  type AgentAccessRow,
} from './agentAccessModel'

defineProps<{
  rows: AgentAccessRow[]
  canConnect: boolean
  loading: boolean
  remoteEndpoint?: string
}>()

const emit = defineEmits<{
  connect: []
  inspect: [row: AgentAccessRow]
  copyConfig: [row: AgentAccessRow]
  rotateRemote: [publicationId: string, row: AgentAccessRow]
  revokeRow: [row: AgentAccessRow]
}>()

function envKind(raw: string): EnvironmentKind {
  if (raw === EnvironmentKind.EnvironmentProduction) return EnvironmentKind.EnvironmentProduction
  if (raw === EnvironmentKind.EnvironmentStaging) return EnvironmentKind.EnvironmentStaging
  if (raw === EnvironmentKind.EnvironmentDevelopment) return EnvironmentKind.EnvironmentDevelopment
  return EnvironmentKind.EnvironmentUnknown
}

function connectionBadgeText(row: AgentAccessRow): string {
  if (row.connectionKind === 'dual') return 'Local + Remote'
  if (row.connectionKind === 'remote') return 'Remote'
  if (row.connectionKind === 'none') return 'No credentials'
  return 'Local'
}

function statusDotClass(row: AgentAccessRow): string {
  if (row.status === 'unresolved' || row.status === 'expired') return 'bg-bad'
  if (row.status === 'expiring' || row.status === 'no_credentials') return 'bg-warn'
  return 'bg-ok'
}

function statusTextClass(row: AgentAccessRow): string {
  if (row.status === 'unresolved' || row.status === 'expired') return 'text-bad'
  if (row.status === 'expiring' || row.status === 'no_credentials') return 'text-warn'
  return 'text-ok'
}
</script>

<template>
  <div class="space-y-3">
    <!-- Empty state -->
    <div
      v-if="!loading && rows.length === 0"
      class="flex flex-col items-center justify-center rounded-xl border border-line bg-surface-2/60 px-6 py-10 text-center"
    >
      <div class="flex size-10 items-center justify-center rounded-xl border border-line bg-surface-3 text-ink-muted">
        <svg viewBox="0 0 24 24" class="size-5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">
          <rect x="3" y="5" width="18" height="14" rx="2.5" />
          <path d="M7.5 10l2.5 2-2.5 2M12.5 14h4" />
        </svg>
      </div>
      <h3 class="mt-3 text-sm font-semibold text-ink">No AI agents have cluster access</h3>
      <p class="mt-1 max-w-md text-xs leading-relaxed text-ink-muted">
        Authorize an AI client such as Cursor, Claude Code, Codex, Gemini CLI, or Grok with explicit namespace and read-only resource permissions. Cluster credentials stay inside Biebie Kube.
      </p>
      <button
        type="button"
        class="mt-4 rounded-lg bg-brand px-3.5 py-1.5 text-xs font-semibold text-surface-1 hover:bg-brand-strong disabled:cursor-not-allowed disabled:opacity-40"
        :disabled="!canConnect"
        @click="emit('connect')"
      >
        Connect agent
      </button>
      <p v-if="!canConnect" class="mt-2 text-[11px] text-warn">
        New agent grants are currently paused in Access policy below.
      </p>
    </div>

    <!-- High-density agent access table -->
    <div v-else-if="rows.length > 0" class="overflow-hidden rounded-xl border border-line bg-surface-2/60">
      <div class="overflow-x-auto">
        <table class="w-full border-collapse text-left text-xs">
          <thead>
            <tr class="border-b border-line bg-surface-2 text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
              <th class="px-3.5 py-2.5">Agent</th>
              <th class="px-3 py-2.5">Connection</th>
              <th class="px-3 py-2.5">Cluster &amp; Scope</th>
              <th class="px-3 py-2.5">Permissions</th>
              <th class="px-3 py-2.5">Access &amp; Activity</th>
              <th class="px-3.5 py-2.5 text-right">Actions</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-line/70">
            <tr
              v-for="row in rows"
              :key="row.key"
              class="transition-colors hover:bg-surface-3/40"
            >
              <!-- Agent display name & user-assigned label note -->
              <td class="px-3.5 py-2.5 align-top">
                <div class="flex items-start gap-2.5">
                  <AgentIcon :kind="row.icon" size="md" />
                  <div class="min-w-0">
                    <button
                      type="button"
                      class="truncate text-left font-semibold text-ink hover:text-brand"
                      @click="emit('inspect', row)"
                    >
                      {{ row.displayName }}
                    </button>
                    <div class="mt-0.5 flex items-center gap-1.5 text-[11px]">
                      <span class="inline-block size-1.5 rounded-full" :class="statusDotClass(row)" />
                      <span :class="statusTextClass(row)">{{ row.statusLabel }}</span>
                      <span class="text-ink-faint" title="Display label assigned when creating the grant; MCP tokens authenticate the credential, not the client binary.">
                        · assigned label
                      </span>
                    </div>
                  </div>
                </div>
              </td>

              <!-- Connection type -->
              <td class="px-3 py-2.5 align-top">
                <span
                  class="inline-flex items-center rounded-md border px-2 py-0.5 text-[11px] font-medium"
                  :class="
                    row.connectionKind === 'local'
                      ? 'border-line-strong bg-surface-3 text-ink-muted'
                      : row.connectionKind === 'none'
                        ? 'border-warn/40 bg-warn/10 text-warn'
                        : 'border-brand/40 bg-brand/10 text-brand'
                  "
                >
                  {{ connectionBadgeText(row) }}
                </span>
                <p v-if="row.remotePublications.length > 1" class="mt-1 text-[10px] text-ink-faint">
                  {{ row.remotePublications.length }} remote credentials
                </p>
              </td>

              <!-- Shared Kubernetes cluster, environment & namespaces -->
              <td class="px-3 py-2.5 align-top">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="font-medium text-ink">{{ row.clusterName }}</span>
                  <EnvironmentBadge v-if="row.environment" :kind="envKind(row.environment)" />
                </div>
                <p class="mt-0.5 max-w-[13rem] truncate text-[11px] text-ink-muted" :title="row.allNamespaces ? 'All namespaces' : row.namespaces.join(', ')">
                  <span class="text-ink-faint">ns:</span> {{ row.namespaceSummary }}
                </p>
              </td>

              <!-- Resource permissions & capabilities -->
              <td class="px-3 py-2.5 align-top">
                <p class="max-w-[14rem] truncate text-ink" :title="row.permissionTitles.join(', ')">
                  {{ row.permissionSummary }}
                </p>
                <div v-if="row.capabilityLabels.length" class="mt-0.5 flex flex-wrap gap-1">
                  <span
                    v-for="cap in row.capabilityLabels"
                    :key="cap"
                    class="text-[10px] text-ink-faint"
                  >
                    {{ cap === 'Read-only observe' ? 'Read-only' : `· ${cap}` }}
                  </span>
                </div>
              </td>

              <!-- Effective expiration & last observed activity -->
              <td class="px-3 py-2.5 align-top">
                <p class="font-medium text-ink">
                  {{ formatRemainingDuration(row.effectiveRemainingSec) }}
                </p>
                <p class="mt-0.5 text-[11px] text-ink-faint">
                  {{ formatRelativeActivity(row.lastObservedAt) }}
                </p>
              </td>

              <!-- Secondary actions -->
              <td class="px-3.5 py-2.5 text-right align-top">
                <div class="inline-flex flex-wrap items-center justify-end gap-1">
                  <button
                    type="button"
                    class="rounded-md border border-line px-2 py-1 text-[11px] text-ink-muted hover:border-line-strong hover:text-ink"
                    @click="emit('inspect', row)"
                  >
                    Permissions
                  </button>
                  <button
                    v-if="row.grant && row.connectionKind !== 'none'"
                    type="button"
                    class="rounded-md border border-line px-2 py-1 text-[11px] text-ink-muted hover:border-line-strong hover:text-ink"
                    :title="row.connectionKind === 'remote' ? 'Copy remote MCP endpoint URL' : row.connectionKind === 'local' ? 'Copy local MCP client snippet' : 'Copy setup snippet'"
                    @click="emit('copyConfig', row)"
                  >
                    {{ row.connectionKind === 'remote' ? 'Copy endpoint' : 'Copy setup' }}
                  </button>
                  <button
                    v-if="row.grant && row.remotePublications.length === 1"
                    type="button"
                    class="rounded-md border border-line px-2 py-1 text-[11px] text-ink-muted hover:border-line-strong hover:text-ink"
                    @click="emit('rotateRemote', row.remotePublications[0]!.id, row)"
                  >
                    Rotate token
                  </button>
                  <button
                    type="button"
                    class="rounded-md border border-line px-2 py-1 text-[11px] text-bad hover:border-bad/50 hover:bg-bad/10"
                    @click="emit('revokeRow', row)"
                  >
                    Revoke
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2 border-t border-line bg-surface-2/80 px-3.5 py-2 text-[11px] text-ink-faint">
        <span>
          An authorized entry means valid credentials exist — MCP is request-driven and does not hold a persistent client identity socket.
        </span>
        <span v-if="remoteEndpoint" class="font-mono">Remote: {{ remoteEndpoint }}</span>
      </div>
    </div>
  </div>
</template>
