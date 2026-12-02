<script setup lang="ts">
import { useToast } from '@nuxt/ui/composables'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, ApiError, idempotencyKey, type Breaker, type Campaign, type Message } from '../api/client'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import FailedRecipients from '../components/FailedRecipients.vue'
import Metric from '../components/Metric.vue'
import StatusBadge from '../components/StatusBadge.vue'
import ThroughputChart from '../components/ThroughputChart.vue'
import { can } from '../session'

interface Count { channel: string; variant: string; language: string; status: string; skip_reason?: string; count: number }
interface Engagement { channel: string; variant: string; delivered: number; opened: number; clicked: number }
interface Dispatch {
  status: string; pause_reason?: string; members: Record<string, number>; counts: Count[]; engagement: Engagement[]
  throughput: { at: string; channel: string; sent: number }[]; waiting: Record<string, number>; send_at: string
}

const { t, n, d } = useI18n()
const route = useRoute()
const tenant = route.params.tenant as string
const id = route.params.id as string
const toast = useToast()

const campaign = ref<Campaign | null>(null)
const dispatch = ref<Dispatch | null>(null)
const failed = ref<Message[]>([])
const breakers = ref<Breaker[]>([])
const busy = ref('')
// Launch hands the campaign to the sender through a job; until it is accepted there is no dispatch
// (DECISIONS.md, 39).
const handover = ref<'pending' | 'failed' | null>(null)
const handoverCode = ref('')
let source: EventSource | null = null

const channels = computed<string[]>(() => campaign.value?.plan?.channels ?? [])
const sum = (ch: string, pred: (c: Count) => boolean) =>
  (dispatch.value?.counts ?? []).filter((c) => c.channel === ch && pred(c)).reduce((a, c) => a + c.count, 0)
const sentStatuses = ['sent', 'delivered', 'undelivered']
function stats(ch: string) {
  return {
    total: sum(ch, () => true),
    sent: sum(ch, (c) => sentStatuses.includes(c.status)),
    delivered: sum(ch, (c) => c.status === 'delivered'),
    queued: sum(ch, (c) => c.status === 'queued' || c.status === 'sending'),
    retrying: sum(ch, (c) => c.status === 'retrying'),
    failed: sum(ch, (c) => c.status === 'failed' || c.status === 'dead' || c.status === 'undelivered'),
    // Reached on an earlier channel of a fallback (DECISIONS.md, 41): not a missed customer.
    skipped: sum(ch, (c) => c.status === 'skipped' && c.skip_reason !== 'fallback_not_needed'),
  }
}
const skipReasons = computed(() => {
  const out: Record<string, number> = {}
  for (const c of dispatch.value?.counts ?? []) if (c.status === 'skipped' && c.skip_reason) out[c.skip_reason] = (out[c.skip_reason] ?? 0) + c.count
  return out
})
const variants = computed(() => {
  const rows: Record<string, { variant: string; channel: string; sent: number; e: Engagement }> = {}
  for (const e of dispatch.value?.engagement ?? []) {
    const sent = (dispatch.value?.counts ?? []).filter((c) => c.channel === e.channel && c.variant === e.variant && sentStatuses.includes(c.status)).reduce((a, c) => a + c.count, 0)
    rows[e.channel + e.variant] = { variant: e.variant, channel: e.channel, sent, e }
  }
  return Object.values(rows)
})
const rate = (a: number, b: number) => (b > 0 ? n(a / b, 'percent') : '—')
// The retry endpoint takes at most this many ids (contracts/api.yaml).
const retryMax = 10000
// "Retry all" queues dead messages only; rejected (failed) ones are retried when picked by hand.
const retryable = computed(() => (dispatch.value?.counts ?? []).filter((c) => c.status === 'dead').reduce((a, c) => a + c.count, 0))
const finished = computed(() => ['completed', 'cancelled', 'failed'].includes(dispatch.value?.status ?? ''))
const confirmCancel = ref(false)
// Totals over every channel, for the closing summary and the failed list.
const totals = computed(() => {
  const all = channels.value.map(stats)
  const add = (k: keyof ReturnType<typeof stats>) => all.reduce((a, s) => a + s[k], 0)
  return { sent: add('sent'), failed: add('failed'), skipped: add('skipped') }
})
// Status changes are read aloud; the counters update every second and are not.
const announce = ref('')
watch(() => dispatch.value?.status, (s, prev) => {
  if (s && prev && s !== prev) announce.value = t('live.status_now', { status: t(`status.${s}`) })
})
// The failed list follows the failed counter, so the two never disagree for long.
watch(() => totals.value.failed, (now, before) => {
  if (now !== before) void loadFailed()
})

function fail(e: unknown) {
  toast.add({ title: t(`error.${e instanceof ApiError ? e.code : 'internal'}`), color: 'error', icon: 'i-lucide-circle-x' })
}

const listMessages = async (query: string) =>
  (await api.get<{ messages: Message[] }>(`/t/${tenant}/campaigns/${id}/messages?${query}`)).messages

// Retryable and undelivered messages are loaded apart, so undelivered ones never crowd out the ones
// that can be retried.
async function loadFailed() {
  try {
    const [retry, lost] = await Promise.all([listMessages('status=failed,dead&limit=200'), listMessages('status=undelivered&limit=200')])
    failed.value = [...retry, ...lost]
  } catch {
    failed.value = []
  }
}

async function retryableIds() {
  const ids: string[] = []
  let after = ''
  for (;;) {
    const page = await listMessages(`status=dead&limit=1000${after ? `&after=${after}` : ''}`)
    ids.push(...page.map((m) => m.id))
    if (page.length < 1000 || ids.length >= retryMax) return ids.slice(0, retryMax)
    after = page[page.length - 1].id
  }
}
async function loadBreakers() {
  breakers.value = (await api.get<{ breakers: Breaker[] }>(`/t/${tenant}/breakers`).catch(() => ({ breakers: [] }))).breakers
}

function connect() {
  source?.close()
  source = new EventSource(`/api/t/${tenant}/campaigns/${id}/live`)
  source.addEventListener('handover', (ev) => {
    const data = JSON.parse((ev as MessageEvent).data) as { status: 'pending' | 'failed'; code?: string }
    handover.value = data.status
    if (data.status === 'failed') {
      handoverCode.value = data.code ?? 'handover_unavailable'
      source?.close()
    }
  })
  source.addEventListener('dispatch', (ev) => {
    handover.value = null
    const prev = dispatch.value?.status
    dispatch.value = JSON.parse((ev as MessageEvent).data)
    if (prev !== dispatch.value?.status || finished.value) void loadFailed()
    if (finished.value) source?.close()
  })
}

async function control(action: 'pause' | 'resume' | 'cancel') {
  busy.value = action
  try {
    dispatch.value = await api.post<Dispatch>(`/t/${tenant}/campaigns/${id}/dispatch/${action}`, {}, { 'Idempotency-Key': idempotencyKey() })
    if (action === 'resume') connect()
  } catch (e) {
    fail(e)
  } finally {
    busy.value = ''
  }
}

async function retry(target: string[] | 'all') {
  busy.value = 'retry'
  try {
    const ids = target === 'all' ? await retryableIds() : target
    const res = await api.post<{ queued: number }>(`/t/${tenant}/campaigns/${id}/messages/retry`, { message_ids: ids }, { 'Idempotency-Key': idempotencyKey() })
    toast.add({ title: t('live.retried', { n: res.queued }), icon: 'i-lucide-rotate-cw' })
    await loadFailed()
    connect()
  } catch (e) {
    fail(e)
  } finally {
    busy.value = ''
  }
}

async function setBreaker(ch: string, mode: string) {
  try {
    await api.put(`/t/${tenant}/breakers/${ch}`, { mode })
    await loadBreakers()
  } catch (e) {
    fail(e)
  }
}

onMounted(async () => {
  campaign.value = await api.get<Campaign>(`/t/${tenant}/campaigns/${id}`)
  if (campaign.value.handover_error) {
    handover.value = 'failed'
    handoverCode.value = campaign.value.handover_error
    return
  }
  connect()
  await Promise.all([loadFailed(), loadBreakers()])
})
onUnmounted(() => source?.close())
</script>

<template>
  <UDashboardPanel>
    <template #header>
      <UDashboardNavbar :title="campaign?.name ?? ''">
        <template #leading>
          <UButton icon="i-lucide-arrow-left" variant="ghost" color="neutral" :to="`/t/${tenant}/campaigns`" :aria-label="t('common.back')" />
        </template>
        <template #trailing>
          <StatusBadge v-if="dispatch" kind="dispatch" :value="dispatch.status" />
          <span v-if="dispatch && !finished" class="live-dot" role="img" :aria-label="t('live.live')" />
        </template>
        <template #right>
          <template v-if="dispatch && can(tenant, 'launch')">
            <UButton v-if="dispatch.status === 'sending'" icon="i-lucide-pause" variant="soft" :loading="busy === 'pause'" :label="t('live.pause')" @click="control('pause')" />
            <UButton v-if="dispatch.status === 'paused'" icon="i-lucide-play" :loading="busy === 'resume'" :label="t('live.resume')" @click="control('resume')" />
            <UButton
              v-if="!finished" icon="i-lucide-ban" variant="ghost" color="neutral" :label="t('live.cancel')" :aria-label="t('live.cancel')"
              :ui="{ label: 'hidden sm:inline' }" @click="confirmCancel = true"
            />
          </template>
        </template>
      </UDashboardNavbar>
    </template>

    <template #body>
      <div v-if="handover === 'pending'" class="flex items-center gap-2 rounded border border-info/40 bg-info/5 p-3 text-[13px]" role="status">
        <UIcon name="i-lucide-loader-circle" class="size-4 animate-spin" />{{ t('live.handing_over') }}
      </div>
      <div v-else-if="handover === 'failed'" class="rounded border border-error/40 bg-error/5 p-3 text-[13px]" role="alert">
        {{ t(`live.${handoverCode}`) }}
      </div>
      <USkeleton v-else-if="!dispatch || !campaign" class="h-64 w-full" />
      <div v-else class="space-y-4">
        <p class="sr-only" aria-live="polite">{{ announce }}</p>
        <div v-if="finished" class="rounded border border-default bg-default p-4 text-[13px]" role="status">
          <p class="font-semibold text-highlighted">{{ t(`live.finished_${dispatch.status}`) }}</p>
          <p class="mt-1 text-toned">{{ t('live.summary', { sent: n(totals.sent, 'integer'), failed: n(totals.failed, 'integer'), skipped: n(totals.skipped, 'integer') }) }}</p>
        </div>
        <div v-if="dispatch.status === 'paused' && dispatch.pause_reason" class="rounded border border-warning/40 bg-warning/5 p-3 text-[13px]" role="status">
          {{ t(`pause_reason.${dispatch.pause_reason}`) }}
        </div>
        <div v-if="dispatch.status === 'scheduled'" class="rounded border border-info/40 bg-info/5 p-3 text-[13px]" role="status">
          {{ t('live.scheduled_for', { at: d(new Date(dispatch.send_at), 'short') }) }}
        </div>

        <section v-for="ch in channels" :key="ch" class="rounded border border-default bg-default">
          <h2 class="panel-title flex items-center gap-1.5 px-4 pt-3">
            <UIcon :name="ch === 'sms' ? 'i-lucide-message-square' : 'i-lucide-mail'" class="size-3.5" />{{ t(`channel.${ch}`) }}
            <span class="font-normal normal-case tracking-normal text-muted">· {{ t('live.audience', { n: n(dispatch.members[ch] ?? 0, 'integer') }) }}</span>
          </h2>
          <div class="mt-2 grid grid-cols-2 gap-px border-t border-default bg-(--ui-border) sm:grid-cols-3 lg:grid-cols-6">
            <Metric :label="t('live.sent')" :value="n(stats(ch).sent, 'integer')" />
            <Metric :label="t('live.delivered')" :value="n(stats(ch).delivered, 'integer')" :note="rate(stats(ch).delivered, stats(ch).sent)" />
            <Metric :label="t('live.in_queue')" :value="n(stats(ch).queued, 'integer')" />
            <Metric :label="t('live.retrying')" :value="n(stats(ch).retrying, 'integer')" :note="t('live.with_backoff')" :tone="stats(ch).retrying ? 'warning' : undefined" />
            <Metric :label="t('live.failed')" :value="n(stats(ch).failed, 'integer')" :tone="stats(ch).failed ? 'error' : undefined" :note="t('live.failed_note')" />
            <Metric :label="t('live.skipped')" :value="n(stats(ch).skipped, 'integer')" :note="t('live.skipped_note')" />
          </div>
        </section>

        <div class="grid gap-4 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
          <section class="rounded border border-default bg-default p-4">
            <h2 class="panel-title mb-2">{{ t('live.throughput') }}</h2>
            <ThroughputChart :points="dispatch.throughput" :channels="channels" :live="!finished" />
          </section>
          <section class="space-y-4">
            <div class="rounded border border-default bg-default p-4">
              <h2 class="panel-title mb-2">{{ t('live.waiting') }}</h2>
              <p v-if="!Object.keys(dispatch.waiting).length" class="text-[13px] text-muted">{{ t('live.nothing_waiting') }}</p>
              <div v-for="(count, reason) in dispatch.waiting" :key="reason" class="kv"><span class="text-muted">{{ t(`wait.${reason}`) }}</span><span class="kv-leader" /><span class="num">{{ n(count, 'integer') }}</span></div>
              <h3 v-if="Object.keys(skipReasons).length" class="panel-title mb-2 mt-4">{{ t('live.skip_reasons') }}</h3>
              <div v-for="(count, reason) in skipReasons" :key="reason" class="kv"><span class="text-muted">{{ t(`skip.${reason}`) }}</span><span class="kv-leader" /><span class="num">{{ n(count, 'integer') }}</span></div>
            </div>
            <div class="rounded border border-default bg-default p-4">
              <h2 class="panel-title mb-2">{{ t('live.breakers') }}</h2>
              <div v-for="b in breakers.filter((x) => channels.includes(x.channel))" :key="b.channel" class="flex items-center justify-between gap-2 py-1">
                <span class="text-[13px]">{{ t(`channel.${b.channel}`) }}</span>
                <span class="flex items-center gap-1.5">
                  <UBadge v-if="b.mode !== 'auto'" :label="t(`breaker_mode.${b.mode}`)" variant="outline" color="warning" size="sm" />
                  <StatusBadge kind="breaker" :value="b.state" size="sm" />
                  <UDropdownMenu v-if="can(tenant, 'admin')" :items="['auto', 'open', 'closed'].map((m) => ({ label: t(`breaker_mode.${m}`), onSelect: () => setBreaker(b.channel, m) }))">
                    <UButton size="xs" variant="ghost" color="neutral" icon="i-lucide-ellipsis" :aria-label="t('live.breaker_mode')" />
                  </UDropdownMenu>
                </span>
              </div>
            </div>
          </section>
        </div>

        <section v-if="variants.length" class="overflow-hidden rounded border border-default bg-default">
          <h2 class="panel-title px-4 pt-3">{{ t('live.variants') }}</h2>
          <table class="mt-2 w-full text-[13px]">
            <thead class="bg-muted text-[11px] font-bold uppercase tracking-wider text-toned">
              <tr>
                <th class="px-4 py-2 text-start">{{ t('live.variant') }}</th><th class="px-4 py-2 text-start">{{ t('live.channel') }}</th>
                <th class="px-4 py-2 text-end">{{ t('live.sent') }}</th><th class="px-4 py-2 text-end">{{ t('live.delivery_rate') }}</th>
                <th class="px-4 py-2 text-end">{{ t('live.open_rate') }}</th><th class="px-4 py-2 text-end">{{ t('live.click_rate') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="v in variants" :key="v.channel + v.variant" class="border-t border-default">
                <td class="px-4 py-2 font-semibold">{{ v.variant }}</td><td class="px-4 py-2">{{ t(`channel.${v.channel}`) }}</td>
                <td class="num px-4 py-2 text-end">{{ n(v.sent, 'integer') }}</td>
                <td class="num px-4 py-2 text-end">{{ rate(v.e.delivered, v.sent) }}</td>
                <td class="num px-4 py-2 text-end">{{ v.channel === 'email' ? rate(v.e.opened, v.e.delivered) : '—' }}</td>
                <td class="num px-4 py-2 text-end">{{ rate(v.e.clicked, v.e.delivered) }}</td>
              </tr>
            </tbody>
          </table>
        </section>

        <ConfirmDialog
          v-model:open="confirmCancel" :title="t('live.cancel_title')" :description="t('live.cancel_description')"
          :confirm-label="t('live.cancel')" color="error" icon="i-lucide-ban" :busy="busy === 'cancel'"
          @confirm="control('cancel').then(() => (confirmCancel = false))"
        />

        <FailedRecipients
          :messages="failed"
          :retryable="retryable"
          :can-retry="can(tenant, 'launch')"
          :busy="busy === 'retry'"
          :export-href="`/api/t/${tenant}/campaigns/${id}/messages.csv`"
          @retry="retry"
        />
      </div>
    </template>
  </UDashboardPanel>
</template>
