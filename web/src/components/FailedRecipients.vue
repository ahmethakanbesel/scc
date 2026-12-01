<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Message } from '../api/client'
import StatusBadge from './StatusBadge.vue'

// The sender queues failed (rejected) and dead (unknown outcome) messages again. Undelivered ones were
// accepted by the provider and reported lost later; they are listed but can't be retried.
const retryableStatuses = ['failed', 'dead']

const props = defineProps<{
  messages: Message[]
  // All retryable messages of the send, which may be more than the listed ones.
  retryable: number
  canRetry: boolean
  busy: boolean
  exportHref: string
}>()
const emit = defineEmits<{ retry: [target: string[] | 'all'] }>()

const { t, n } = useI18n()
const selected = ref<Set<string>>(new Set())
const pending = ref<'all' | 'selected'>('all')

const groups = computed(() =>
  [
    { key: 'can_retry', selectable: true, rows: props.messages.filter((m) => retryableStatuses.includes(m.status)) },
    { key: 'not_delivered', selectable: false, rows: props.messages.filter((m) => !retryableStatuses.includes(m.status)) },
  ].filter((g) => g.rows.length),
)

// Retried messages leave the list, and with it the selection.
watch(
  () => props.messages,
  (messages) => {
    const ids = new Set(messages.map((m) => m.id))
    selected.value = new Set([...selected.value].filter((id) => ids.has(id)))
  },
)

function toggle(id: string) {
  const s = new Set(selected.value)
  if (s.has(id)) s.delete(id)
  else s.add(id)
  selected.value = s
}

function retry(target: 'all' | 'selected') {
  pending.value = target
  emit('retry', target === 'all' ? 'all' : [...selected.value])
}
</script>

<template>
  <section class="overflow-hidden rounded border border-default bg-default">
    <div class="flex items-center justify-between px-4 pt-3">
      <h2 class="panel-title">{{ t('live.failed_recipients') }}</h2>
      <span class="flex gap-2">
        <UButton size="xs" variant="ghost" icon="i-lucide-download" :href="exportHref" :label="t('live.export')" />
        <template v-if="canRetry">
          <UButton
            v-if="selected.size"
            data-test="retry-selected"
            size="xs"
            variant="soft"
            icon="i-lucide-rotate-cw"
            :disabled="busy"
            :loading="busy && pending === 'selected'"
            :label="t('live.retry_selected', { n: n(selected.size, 'integer') })"
            @click="retry('selected')"
          />
          <UButton
            data-test="retry-all"
            size="xs"
            icon="i-lucide-rotate-cw"
            :disabled="!retryable || busy"
            :loading="busy && pending === 'all'"
            :label="t('live.retry_all', { n: n(retryable, 'integer') })"
            @click="retry('all')"
          />
        </template>
      </span>
    </div>
    <p v-if="!messages.length" class="px-4 py-3 text-[13px] text-muted">{{ t('live.no_failures') }}</p>
    <table v-else class="mt-2 w-full text-[13px]">
      <thead class="bg-muted text-[11px] font-bold uppercase tracking-wider text-toned">
        <tr>
          <th class="w-8 px-4 py-2"><span class="sr-only">{{ t('live.select') }}</span></th>
          <th class="px-4 py-2 text-start">{{ t('live.customer') }}</th><th class="px-4 py-2 text-start">{{ t('live.channel') }}</th>
          <th class="px-4 py-2 text-start">{{ t('live.status') }}</th><th class="px-4 py-2 text-start">{{ t('live.reason') }}</th>
          <th class="px-4 py-2 text-end">{{ t('live.attempts') }}</th>
        </tr>
      </thead>
      <tbody v-for="g in groups" :key="g.key" :data-test="g.key">
        <tr class="border-t border-default bg-muted/40">
          <th colspan="6" scope="colgroup" class="px-4 py-2 text-start text-[12px] font-semibold">
            {{ t(`live.${g.key}`) }}
            <span v-if="!g.selectable" class="ms-1 font-normal text-muted">{{ t('live.not_delivered_note') }}</span>
          </th>
        </tr>
        <tr v-for="m in g.rows" :key="m.id" class="border-t border-default">
          <td class="px-4 py-2">
            <UCheckbox v-if="g.selectable && canRetry" :model-value="selected.has(m.id)" :aria-label="t('live.select')" @update:model-value="toggle(m.id)" />
          </td>
          <td class="num px-4 py-2">{{ m.customer_id }}</td><td class="px-4 py-2">{{ t(`channel.${m.channel}`) }}</td>
          <td class="px-4 py-2"><StatusBadge kind="message" :value="m.status" size="sm" /></td>
          <td class="px-4 py-2 font-mono text-[12px]">{{ m.last_error || '—' }}</td>
          <td class="num px-4 py-2 text-end">{{ m.attempts }}</td>
        </tr>
      </tbody>
    </table>
  </section>
</template>
