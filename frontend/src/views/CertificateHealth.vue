<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'

import CertChecksList from '@/components/certhealth/CertChecksList.vue'
import CertDimensionCards from '@/components/certhealth/CertDimensionCards.vue'
import CertFindingsList from '@/components/certhealth/CertFindingsList.vue'
import CertHealthTable from '@/components/certhealth/CertHealthTable.vue'
import CertProviderPanel from '@/components/certhealth/CertProviderPanel.vue'
import CertStatusBadge from '@/components/certhealth/CertStatusBadge.vue'
import CSRTable from '@/components/certhealth/CSRTable.vue'
import NodeChecklist from '@/components/certhealth/NodeChecklist.vue'
import NodeDataImport from '@/components/certhealth/NodeDataImport.vue'
import RotationBindingsCard from '@/components/certhealth/RotationBindingsCard.vue'
import { api, message } from '@/api'
import type { CertHealthReport, CertRecord, IncidentFinding, NodeCertSummary } from '@/types'

const props = defineProps<{ clusterId: string }>()

const report = ref<CertHealthReport | null>(null)
const loading = ref(true)
const error = ref('')

const nodes = computed<NodeCertSummary[]>(() => report.value?.nodes ?? [])
const records = computed<CertRecord[]>(() => report.value?.records ?? [])
const hasImports = computed(() => records.value.some((r: CertRecord) => r.source === 'imported'))
const coverage = computed(() => report.value?.nodeCoverage)

const nodeRecords = computed(() => records.value.filter((r) => !!r.node))
const clusterRecords = computed(() =>
  records.value.filter((r) => r.type === 'api_endpoint_tls' || r.type === 'cluster_ca_public' || r.type === 'ca_bundle'),
)

// Node coverage is shown in its own table; avoid repeating it as a finding.
const problemFindings = computed(() =>
  (report.value?.findings ?? []).filter((f: IncidentFinding) => f.ruleId !== 'cert.node_data_unavailable'),
)

const overallText: Record<string, string> = {
  healthy: 'Every dimension is verified and current.',
  incomplete: 'Some certificates have no current data. Unchecked is not healthy.',
  unknown: 'Part of the picture could not be verified.',
  warning: 'Something needs attention soon.',
  critical: 'Something needs attention now.',
  expired: 'A certificate has expired.',
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    report.value = await api.certificateHealth(props.clusterId)
  } catch (err) {
    error.value = message(err)
    report.value = null
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(() => props.clusterId, load)
</script>

<template>
  <div class="h-full overflow-y-auto px-6 py-6">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h1 class="text-sm font-semibold uppercase tracking-widest text-ink-faint">Certificate health</h1>
        <p class="mt-1 max-w-2xl text-xs leading-relaxed text-ink-muted">
          Read-only. Uses the Kubernetes API, a verified TLS handshake and optional Prometheus; node data comes only from
          output you paste. Nothing is renewed, rotated or approved from here.
        </p>
      </div>
      <button
        class="rounded-lg border border-line px-2.5 py-1 text-xs text-ink-muted hover:text-ink disabled:opacity-40"
        :disabled="loading"
        @click="load"
      >
        Refresh
      </button>
    </div>

    <p v-if="error" class="mt-4 rounded-xl border border-bad/40 bg-bad/10 px-4 py-3 text-sm text-bad">{{ error }}</p>
    <p v-else-if="loading && !report" class="mt-6 text-sm text-ink-muted">Checking certificates…</p>

    <template v-else-if="report">
      <div class="mt-4 flex flex-wrap items-center gap-2.5 rounded-xl border border-line bg-surface-2 px-4 py-3">
        <span class="text-xs text-ink-faint">Overall</span>
        <CertStatusBadge :status="report.overall" />
        <span class="text-xs text-ink">{{ overallText[report.overall] ?? '' }}</span>
        <span v-if="coverage" class="ml-auto text-xs text-ink-muted">
          {{ coverage.checked }}/{{ coverage.total - coverage.notApplicable }} nodes checked
          <template v-if="coverage.stale"> · {{ coverage.stale }} stale</template>
          <template v-if="coverage.notApplicable"> · {{ coverage.notApplicable }} N/A</template>
          · warning ≤ {{ report.thresholds.warningDays }}d · critical ≤ {{ report.thresholds.criticalDays }}d
        </span>
      </div>

      <div class="mt-3"><CertDimensionCards :dimensions="report.dimensions" /></div>

      <div class="mt-3">
        <CertProviderPanel :cluster-id="clusterId" :provider="report.provider" :settings="report.settings" @saved="load" />
      </div>

      <div v-if="problemFindings.length" class="mt-5">
        <CertFindingsList :findings="problemFindings" />
      </div>

      <h2 class="mt-7 text-[11px] font-semibold uppercase tracking-wider text-ink-faint">Checks</h2>
      <p class="mt-1 text-xs leading-relaxed text-ink-muted">
        The same checks run for every provider; those that do not apply show N/A, and cloud-owned certificates show
        provider-managed rather than healthy.
      </p>
      <div class="mt-2"><CertChecksList :checks="report.checks ?? []" /></div>

      <h2 class="mt-8 text-[11px] font-semibold uppercase tracking-wider text-ink-faint">Node coverage</h2>
      <p class="mt-1 text-xs leading-relaxed text-ink-muted">
        A node counts as checked only with current kubelet certificate data (paste, event or Prometheus). Pasted data
        older than {{ report.importFreshnessDays }} days stops counting.
      </p>
      <div class="mt-2"><NodeChecklist :nodes="nodes" /></div>
      <div class="mt-4 flex flex-wrap items-center gap-2">
        <NodeDataImport
          :cluster-id="clusterId"
          :nodes="nodes"
          :has-imports="hasImports"
          :commands="report.commands ?? []"
          :distribution="report.provider?.distribution ?? 'unknown'"
          @imported="load"
        />
      </div>

      <h2 class="mt-8 text-[11px] font-semibold uppercase tracking-wider text-ink-faint">API endpoint and CA bundles</h2>
      <p class="mt-1 text-xs leading-relaxed text-ink-muted">
        Read on every refresh. The endpoint certificate is verified against the kubeconfig CA with a hostname check.
      </p>
      <div class="mt-2"><CertHealthTable :records="clusterRecords" /></div>

      <details v-if="nodeRecords.length" class="mt-6">
        <summary class="cursor-pointer text-[11px] font-semibold uppercase tracking-wider text-ink-faint">
          All node certificates ({{ nodeRecords.length }})
        </summary>
        <div class="mt-2"><CertHealthTable :records="nodeRecords" :show-node="true" /></div>
      </details>

      <h2 class="mt-8 text-[11px] font-semibold uppercase tracking-wider text-ink-faint">CSRs and auto-approval</h2>
      <p v-if="!(report.csrs ?? []).length" class="mt-1 text-xs text-ink-muted">
        No CSRs visible. This does not show rotation works — issued CSRs are deleted after about an hour.
      </p>
      <div v-else class="mt-2"><CSRTable :csrs="report.csrs ?? []" /></div>
      <div class="mt-3"><RotationBindingsCard :bindings="report.bindings ?? []" /></div>

      <ul v-if="report.issues?.length" class="mt-6 space-y-1 text-xs text-warn">
        <li v-for="issue in report.issues" :key="`${issue.scope}-${issue.code}`">{{ issue.scope }}: {{ issue.message }}</li>
      </ul>
    </template>
  </div>
</template>
