<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'

import { api, events, on } from '@/api'
import { useClusterStore } from '@/stores/clusters'
import { usePortForwardStore } from '@/stores/sessions'
import type { KindInfo } from '@/types'

const props = defineProps<{ clusterId: string }>()

const clusters = useClusterStore()
const forwards = usePortForwardStore()
const route = useRoute()

const openKey = 'biebie-kube.nav-groups'
const open = ref<Record<string, boolean>>(readOpen())
const presence = ref<Record<string, number>>({})

type NavItem = { type: 'item'; kind: KindInfo }
type NavSubgroup = { key: string; label: string; kinds: KindInfo[] }
type NavGroup = { type: 'group'; category: string; kinds: KindInfo[]; subgroups: NavSubgroup[] }
type NavEntry = NavItem | NavGroup

/**
 * Argo CD gets its own section rather than a corner of Custom Resources.
 *
 * The definitions are custom resources like any other, but an engineer looking
 * for an application does not think of it as somebody's CRD — they think of it
 * as Argo CD. The kinds are listed here in the order the section reads, and are
 * lifted out of the API-group subtree so neither place is a duplicate of the
 * other.
 */
const argoCategory = 'Argo CD'
const argoKinds = [
  'applications.argoproj.io',
  'applicationsets.argoproj.io',
  'appprojects.argoproj.io',
]

const catalogue = computed(() => clusters.catalogues[props.clusterId] ?? [])
const namespace = computed(() => clusters.sessions[props.clusterId]?.namespace ?? '')
const connected = computed(() => clusters.sessions[props.clusterId]?.state === 'connected')
const activeKind = computed(() => String(route.params.kind ?? ''))
const forwardCount = computed(
  () => forwards.forwards.filter((session) => session.clusterId === props.clusterId).length,
)

const argo = computed<NavGroup | undefined>(() => {
  const kinds = argoKinds
    .map((name) => catalogue.value.find((entry) => entry.kind === name))
    .filter((entry): entry is KindInfo => Boolean(entry))
  if (!kinds.length) return undefined
  return { type: 'group', category: argoCategory, kinds, subgroups: [] }
})

const tree = computed<NavEntry[]>(() => {
  // Argo CD leads, beside Overview, because it is another cluster-wide answer
  // rather than one more list of objects.
  const entries: NavEntry[] = argo.value ? [argo.value] : []
  let group: NavGroup | undefined

  const flush = () => {
    if (group) entries.push(group)
    group = undefined
  }

  for (const kind of catalogue.value) {
    if (argoKinds.includes(kind.kind)) continue
    if (kind.standalone) {
      flush()
      entries.push({ type: 'item', kind })
      continue
    }
    if (!group || group.category !== kind.category) {
      flush()
      group = { type: 'group', category: kind.category, kinds: [], subgroups: [] }
    }
    // A custom resource is filed under its API group. A cluster whose
    // operators installed twenty definitions is otherwise one flat list
    // nobody can scan, and the group is the part an engineer recognises.
    if (kind.custom) {
      const label = kind.group || 'core'
      let subgroup = group.subgroups.find((entry) => entry.label === label)
      if (!subgroup) {
        subgroup = { key: `${kind.category}/${label}`, label, kinds: [] }
        group.subgroups.push(subgroup)
      }
      subgroup.kinds.push(kind)
      continue
    }
    group.kinds.push(kind)
  }
  flush()
  return entries
})

function readOpen(): Record<string, boolean> {
  try {
    const raw = localStorage.getItem(openKey)
    return raw ? (JSON.parse(raw) as Record<string, boolean>) : {}
  } catch {
    return {}
  }
}

function isOpen(category: string): boolean {
  return open.value[category] !== false
}

/**
 * An API group starts closed, unlike a category.
 *
 * The categories are the same six on every cluster and worth showing open. A
 * cluster's API groups are however many its operators brought, so expanding
 * them all would bury the built-in navigation under somebody else's CRDs.
 */
function isSubgroupOpen(key: string): boolean {
  return open.value[key] === true
}

function toggle(category: string) {
  open.value = { ...open.value, [category]: !isOpen(category) }
  localStorage.setItem(openKey, JSON.stringify(open.value))
}

function toggleSubgroup(key: string) {
  open.value = { ...open.value, [key]: !isSubgroupOpen(key) }
  localStorage.setItem(openKey, JSON.stringify(open.value))
}

/** empty is true only when the cluster answered with a zero; unknown stays bright. */
function empty(kind: string): boolean {
  return presence.value[kind] === 0
}

function linkClass(kind: string): string {
  if (activeKind.value === kind) return 'bg-brand/15 text-ink'
  if (empty(kind)) return 'text-ink-faint/50 hover:bg-surface-2 hover:text-ink-faint'
  return 'text-ink-muted hover:bg-surface-2 hover:text-ink'
}

async function refreshCounts() {
  if (!connected.value) {
    presence.value = {}
    return
  }
  try {
    const rows = await api.countResources(props.clusterId, namespace.value)
    const next: Record<string, number> = {}
    for (const row of rows) next[row.kind] = row.count
    presence.value = next
  } catch {
    presence.value = {}
  }
}

watch(activeKind, (kind) => {
  const info = catalogue.value.find((entry) => entry.kind === kind)
  if (!info || info.standalone) return

  if (argoKinds.includes(kind)) {
    open.value = { ...open.value, [argoCategory]: true }
    return
  }

  const next = { ...open.value, [info.category]: true }
  // Reaching a custom resource through search or a deep link must reveal where
  // it lives, not just the section two levels above it.
  if (info.custom) {
    next[`${info.category}/${info.group || 'core'}`] = true
  }
  open.value = next
})

onMounted(refreshCounts)
watch([() => props.clusterId, namespace, connected], refreshCounts)

/**
 * countsDelay throttles the recount a busy cluster would otherwise demand.
 *
 * Counting asks every kind in the sidebar whether it has anything, and a
 * rollout reports a change several times a second. The counts only decide
 * which entries are faded, so they are worth a moment's lag and not worth
 * dozens of requests per second.
 */
const countsDelay = 3000
let countsTimer: ReturnType<typeof setTimeout> | undefined

let stopWatch: (() => void) | undefined
onMounted(() => {
  stopWatch = on(events.resources, (event) => {
    if (event.clusterId !== props.clusterId || countsTimer) return
    countsTimer = setTimeout(() => {
      countsTimer = undefined
      void refreshCounts()
    }, countsDelay)
  })
})
onUnmounted(() => {
  stopWatch?.()
  clearTimeout(countsTimer)
})
</script>

<template>
  <nav class="overflow-y-auto px-1.5 py-2 text-[13px]">
    <RouterLink
      :to="{ name: 'overview', params: { clusterId } }"
      class="flex items-center gap-2 rounded-md px-2 py-1.5"
      :class="route.name === 'overview' ? 'bg-brand/15 text-ink' : 'text-ink-muted hover:bg-surface-2 hover:text-ink'"
    >
      <svg viewBox="0 0 16 16" class="size-3.5 shrink-0" fill="none" aria-hidden="true">
        <rect x="1.5" y="1.5" width="5.5" height="5.5" rx="1" stroke="currentColor" stroke-width="1.2" />
        <rect x="9" y="1.5" width="5.5" height="5.5" rx="1" stroke="currentColor" stroke-width="1.2" />
        <rect x="1.5" y="9" width="5.5" height="5.5" rx="1" stroke="currentColor" stroke-width="1.2" />
        <rect x="9" y="9" width="5.5" height="5.5" rx="1" stroke="currentColor" stroke-width="1.2" />
      </svg>
      Overview
    </RouterLink>

    <RouterLink
      :to="{ name: 'certificates', params: { clusterId } }"
      class="mt-0.5 flex items-center gap-2 rounded-md px-2 py-1.5"
      :class="
        route.name === 'certificates'
          ? 'bg-brand/15 text-ink'
          : 'text-ink-muted hover:bg-surface-2 hover:text-ink'
      "
    >
      <svg viewBox="0 0 16 16" class="size-3.5 shrink-0" fill="none" aria-hidden="true">
        <path
          d="M8 2.5l4.5 2.6v3.8c0 2.4-1.7 4.1-4.5 4.9-2.8-.8-4.5-2.5-4.5-4.9V5.1L8 2.5z"
          stroke="currentColor"
          stroke-width="1.2"
        />
        <path d="M6 8h4M8 6v4" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" />
      </svg>
      Certificates
    </RouterLink>

    <template v-for="entry in tree" :key="entry.type === 'item' ? entry.kind.kind : entry.category">
      <RouterLink
        v-if="entry.type === 'item'"
        :to="{ name: 'resources', params: { clusterId, kind: entry.kind.kind } }"
        class="mt-0.5 flex items-center gap-2 rounded-md px-2 py-1.5"
        :class="linkClass(entry.kind.kind)"
      >
        <svg
          v-if="entry.kind.kind === 'nodes'"
          viewBox="0 0 16 16"
          class="size-3.5 shrink-0"
          fill="none"
          aria-hidden="true"
        >
          <rect x="2" y="2" width="12" height="4" rx="1" stroke="currentColor" stroke-width="1.2" />
          <rect x="2" y="7" width="12" height="4" rx="1" stroke="currentColor" stroke-width="1.2" />
          <path d="M4 13.5h8" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" />
        </svg>
        <svg
          v-else-if="entry.kind.kind === 'namespaces'"
          viewBox="0 0 16 16"
          class="size-3.5 shrink-0"
          fill="none"
          aria-hidden="true"
        >
          <path d="M8 2.5l5 5-5 5-5-5 5-5z" stroke="currentColor" stroke-width="1.2" />
        </svg>
        <svg
          v-else-if="entry.kind.kind === 'events'"
          viewBox="0 0 16 16"
          class="size-3.5 shrink-0"
          fill="none"
          aria-hidden="true"
        >
          <circle cx="8" cy="8" r="5.5" stroke="currentColor" stroke-width="1.2" />
          <path d="M8 5v3.2L10 10" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" />
        </svg>
        <span class="truncate">{{ entry.kind.title }}</span>
      </RouterLink>

      <div v-else class="mt-1">
        <button
          class="flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-ink-muted hover:bg-surface-2 hover:text-ink"
          @click="toggle(entry.category)"
        >
          <svg
            viewBox="0 0 16 16"
            class="size-3 shrink-0 text-ink-faint transition-transform"
            :class="isOpen(entry.category) ? 'rotate-90' : ''"
            fill="none"
            aria-hidden="true"
          >
            <path d="M6 4l5 4-5 4" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
          </svg>
          <svg viewBox="0 0 16 16" class="size-3.5 shrink-0" fill="none" aria-hidden="true">
            <path
              v-if="entry.category === 'Workloads'"
              d="M8 2.5l5 3v5l-5 3-5-3v-5l5-3zM3 5.5l5 3 5-3M8 8.5v5"
              stroke="currentColor"
              stroke-width="1.2"
            />
            <g v-else-if="entry.category === 'Config'">
              <path
                d="M6.2 2.8h3.6l.7 1.6 1.7.7.7 1.7-1.2 1.4 1.2 1.4-.7 1.7-1.7.7-.7 1.6H6.2l-.7-1.6-1.7-.7-.7-1.7 1.2-1.4-1.2-1.4.7-1.7 1.7-.7.7-1.6z"
                stroke="currentColor"
                stroke-width="1.2"
              />
              <circle cx="8" cy="8" r="1.6" stroke="currentColor" stroke-width="1.2" />
            </g>
            <path
              v-else-if="entry.category === 'Network'"
              d="M5 4.5h6M8 4.5v7M5 11.5h6M3.5 7h3M9.5 9h3"
              stroke="currentColor"
              stroke-width="1.2"
              stroke-linecap="round"
            />
            <path
              v-else-if="entry.category === 'Storage'"
              d="M3 5c0-1.2 2.2-2.2 5-2.2s5 1 5 2.2v6c0 1.2-2.2 2.2-5 2.2s-5-1-5-2.2V5zM3 5c0 1.2 2.2 2.2 5 2.2s5-1 5-2.2"
              stroke="currentColor"
              stroke-width="1.2"
            />
            <path
              v-else-if="entry.category === 'Custom Resources'"
              d="M6.5 2.5h3v1.6a1.4 1.4 0 002.4 1l1.1 1.1a1.4 1.4 0 00-1 2.4v3h-1.6a1.4 1.4 0 00-2.8 0H5.5v-3a1.4 1.4 0 000-2.8v-1.6h1z"
              stroke="currentColor"
              stroke-width="1.2"
            />
            <g v-else-if="entry.category === 'Argo CD'">
              <circle cx="8" cy="8" r="5.5" stroke="currentColor" stroke-width="1.2" />
              <circle cx="8" cy="8" r="1.8" stroke="currentColor" stroke-width="1.2" />
              <path d="M8 2.5v2M13.5 8h-2" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" />
            </g>
            <path
              v-else
              d="M8 2.8l4.5 2v3.4c0 2.6-1.8 4.4-4.5 5.3-2.7-.9-4.5-2.7-4.5-5.3V4.8l4.5-2z"
              stroke="currentColor"
              stroke-width="1.2"
            />
          </svg>
          <span class="truncate font-medium">{{ entry.category }}</span>
        </button>

        <div v-if="isOpen(entry.category)" class="ml-3 border-l border-line/80 py-0.5 pl-2">
          <RouterLink
            v-if="entry.category === 'Argo CD'"
            :to="{ name: 'argocd', params: { clusterId } }"
            class="mt-px block truncate rounded-md px-2 py-1"
            :class="
              route.name === 'argocd'
                ? 'bg-brand/15 text-ink'
                : 'text-ink-muted hover:bg-surface-2 hover:text-ink'
            "
          >
            Dashboard
          </RouterLink>
          <RouterLink
            v-for="kind in entry.kinds"
            :key="kind.kind"
            :to="{ name: 'resources', params: { clusterId, kind: kind.kind } }"
            class="mt-px block truncate rounded-md px-2 py-1"
            :class="linkClass(kind.kind)"
          >
            {{ kind.title }}
          </RouterLink>
          <RouterLink
            v-if="entry.category === 'Network'"
            :to="{ name: 'forwards' }"
            class="mt-px block truncate rounded-md px-2 py-1"
            :class="
              route.name === 'forwards'
                ? 'bg-brand/15 text-ink'
                : forwardCount
                  ? 'text-ink-muted hover:bg-surface-2 hover:text-ink'
                  : 'text-ink-faint/50 hover:bg-surface-2 hover:text-ink-faint'
            "
          >
            Port Forwarding
          </RouterLink>

          <div v-for="subgroup in entry.subgroups" :key="subgroup.key" class="mt-px">
            <button
              class="flex w-full items-center gap-1.5 rounded-md px-2 py-1 text-left text-ink-muted hover:bg-surface-2 hover:text-ink"
              @click="toggleSubgroup(subgroup.key)"
            >
              <svg
                viewBox="0 0 16 16"
                class="size-3 shrink-0 text-ink-faint transition-transform"
                :class="isSubgroupOpen(subgroup.key) ? 'rotate-90' : ''"
                fill="none"
                aria-hidden="true"
              >
                <path d="M6 4l5 4-5 4" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
              </svg>
              <span class="truncate font-mono text-[11px]">{{ subgroup.label }}</span>
            </button>

            <div v-if="isSubgroupOpen(subgroup.key)" class="ml-3 border-l border-line/80 py-0.5 pl-2">
              <RouterLink
                v-for="kind in subgroup.kinds"
                :key="kind.kind"
                :to="{ name: 'resources', params: { clusterId, kind: kind.kind } }"
                class="mt-px block truncate rounded-md px-2 py-1"
                :class="linkClass(kind.kind)"
              >
                {{ kind.title }}
              </RouterLink>
            </div>
          </div>
        </div>
      </div>
    </template>

    <p v-if="!tree.length" class="px-2 py-4 text-xs text-ink-faint">
      Connect to load this cluster's resource types.
    </p>
  </nav>
</template>
