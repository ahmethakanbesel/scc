<script setup lang="ts">
import { useToast } from '@nuxt/ui/composables'
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, ApiError, idempotencyKey, postStream, type Campaign, type Piece, type PlanRevision, type Problem, type Reach, type Settings } from '../api/client'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import PieceCard from '../components/PieceCard.vue'
import PlanProposal from '../components/PlanProposal.vue'
import ProblemList from '../components/ProblemList.vue'
import RevisionBox from '../components/RevisionBox.vue'
import RuleView from '../components/RuleView.vue'
import SendSummary from '../components/SendSummary.vue'
import StatusBadge from '../components/StatusBadge.vue'
import { channelsText, expectedMessages, fallbackReach } from '../plan'
import { can } from '../session'
import { parseStream } from '../stream'

const { t, n, d } = useI18n()
const route = useRoute()
const router = useRouter()
const tenant = route.params.tenant as string
const id = route.params.id as string
const toast = useToast()

const campaign = ref<Campaign | null>(null)
const reach = ref<Reach | null>(null)
const fallback = computed(() => (campaign.value?.plan && reach.value ? fallbackReach(campaign.value.plan, reach.value) : null))
const error = ref('')
const generating = ref(false)
// Raw streamed replies per "language|variant": generation (streams) and revision proposals (revStreams).
const streams = reactive<Record<string, string>>({})
const revStreams = reactive<Record<string, string>>({})
const parsed = computed(() => Object.fromEntries(Object.entries(streams).map(([k, v]) => [k, parseStream(v)])))
const parsedRev = computed(() => Object.fromEntries(Object.entries(revStreams).map(([k, v]) => [k, parseStream(v)])))
// Read aloud once per finished piece, not per streamed token.
const announce = ref('')
// "received" shows content as a customer gets it; "template" shows the placeholders.
const view = ref<'received' | 'template'>('received')
// Approve, launch and cancel each ask first (PRODUCT.md, principle 1).
const confirming = ref<'approve' | 'launch' | 'cancel' | null>(null)
const confirmOpen = computed({ get: () => confirming.value !== null, set: (v) => { if (!v) confirming.value = null } })
const settings = ref<Settings | null>(null)
const approvedHeading = ref<HTMLElement | null>(null)
const messages = computed(() => (campaign.value?.plan && reach.value ? expectedMessages(campaign.value.plan, reach.value) : null))
const hasContent = computed(() => !!campaign.value?.pieces.some((p) => Object.keys(p.fields).length))
const editingRule = ref(false)
const ruleText = ref('')
const planProblems = ref<Problem[]>([])
const busy = ref('')

// Plain-language revisions (DECISIONS.md, 38): proposals only, saved when accepted.
const planBox = ref<InstanceType<typeof RevisionBox> | null>(null)
const contentBox = ref<InstanceType<typeof RevisionBox> | null>(null)
const planProposal = ref<PlanRevision | null>(null)
const proposalReach = ref<Reach | null>(null)
const revisingContent = ref(false)
const contentScope = ref('all')
const proposals = reactive<Record<string, { pieces: Piece[]; code?: string }>>({})

const writable = computed(() => can(tenant, 'write') && campaign.value && ['draft', 'ready', 'approved'].includes(campaign.value.status))
const scopeItems = computed(() => [
  { label: t('revise.scope_all'), value: 'all' },
  ...rows.value.map((r) => ({ label: `${r.lang.toUpperCase()} · ${t('campaign.variant', { key: r.variant.key })}`, value: `${r.lang}|${r.variant.key}` })),
])
const rows = computed(() => {
  const c = campaign.value
  if (!c?.plan) return []
  return c.languages.flatMap((lang) =>
    c.plan!.variants.map((v) => ({
      lang,
      variant: v,
      pieces: c.pieces.filter((p) => p.language === lang && p.variant === v.key),
    })),
  )
})

function fail(e: unknown) {
  const code = e instanceof ApiError ? e.code : 'internal'
  toast.add({ title: t(`error.${code}`), color: 'error', icon: 'i-lucide-circle-x' })
}

async function load() {
  try {
    campaign.value = await api.get<Campaign>(`/t/${tenant}/campaigns/${id}`)
    if (campaign.value.status === 'launched') {
      router.replace(`/t/${tenant}/campaigns/${id}/live`)
      return
    }
    void preview()
  } catch (e) {
    error.value = e instanceof ApiError && e.status === 404 ? 'error.not_found' : 'error.internal'
  }
}

async function preview() {
  if (!campaign.value?.plan) return
  try {
    reach.value = await api.post<Reach>(`/t/${tenant}/preview`, { rule: campaign.value.plan.segment })
  } catch {
    reach.value = null
  }
}

function editRule() {
  ruleText.value = JSON.stringify(campaign.value?.plan?.segment, null, 2)
  editingRule.value = true
  planProblems.value = []
}

async function saveRule() {
  const c = campaign.value!
  let segment: unknown
  try {
    segment = JSON.parse(ruleText.value)
  } catch {
    planProblems.value = [{ path: '/segment', code: 'not_json' }]
    return
  }
  busy.value = 'plan'
  try {
    campaign.value = await api.put<Campaign>(`/t/${tenant}/campaigns/${id}/plan`, { plan: { ...c.plan, segment }, version: c.version })
    editingRule.value = false
    void preview()
  } catch (e) {
    if (e instanceof ApiError && e.status === 422) planProblems.value = (e.body as any).problems
    else fail(e)
  } finally {
    busy.value = ''
  }
}

async function generate(only?: { language: string; variant: string }) {
  generating.value = true
  try {
    await postStream(`/t/${tenant}/campaigns/${id}/content/generate`, only ? { only: [only] } : {}, (event, data) => {
      const key = `${data.language}|${data.variant}`
      if (event === 'piece_started') streams[key] = ''
      else if (event === 'delta') streams[key] = (streams[key] ?? '') + data.text
      else if (event === 'piece_done') {
        const p = data.piece as Piece
        const c = campaign.value!
        const i = c.pieces.findIndex((x) => x.channel === p.channel && x.language === p.language && x.variant === p.variant)
        if (i >= 0) c.pieces[i] = p
        delete streams[`${p.language}|${p.variant}`]
        announce.value = t('campaign.piece_written', { language: p.language.toUpperCase(), variant: p.variant, channel: t(`channel.${p.channel}`) })
      } else if (event === 'done') campaign.value = data.campaign
      else if (event === 'error') fail(new ApiError(500, data.code))
    })
  } catch (e) {
    fail(e)
  } finally {
    generating.value = false
  }
}

async function proposePlan(instruction: string) {
  busy.value = 'revise_plan'
  planProposal.value = null
  proposalReach.value = null
  try {
    planProposal.value = await api.post<PlanRevision>(`/t/${tenant}/campaigns/${id}/plan/revise`, { instruction })
    if (JSON.stringify(planProposal.value.plan.segment) !== JSON.stringify(campaign.value?.plan?.segment)) {
      api.post<Reach>(`/t/${tenant}/preview`, { rule: planProposal.value.plan.segment }).then((r) => (proposalReach.value = r), () => {})
    }
  } catch (e) {
    fail(e)
  } finally {
    busy.value = ''
  }
}

async function acceptPlan() {
  busy.value = 'accept_plan'
  try {
    campaign.value = await api.put<Campaign>(`/t/${tenant}/campaigns/${id}/plan`, { plan: planProposal.value!.plan, version: campaign.value!.version })
    planProposal.value = null
    planBox.value?.clear()
    if (proposalReach.value) reach.value = proposalReach.value
    else void preview()
  } catch (e) {
    fail(e)
    await load()
  } finally {
    busy.value = ''
  }
}

async function proposeContent(instruction: string) {
  revisingContent.value = true
  for (const k of Object.keys(proposals)) delete proposals[k]
  const [language, variant] = contentScope.value.split('|')
  try {
    await postStream(`/t/${tenant}/campaigns/${id}/content/revise`, { instruction, only: variant ? [{ language, variant }] : [] }, (event, data) => {
      const key = `${data.language}|${data.variant}`
      if (event === 'piece_started') revStreams[key] = ''
      else if (event === 'delta') revStreams[key] = (revStreams[key] ?? '') + data.text
      else if (event === 'proposal') {
        proposals[key] = { pieces: data.pieces, code: data.code }
        delete revStreams[key]
        announce.value = t('revise.proposal_ready', { language: String(data.language).toUpperCase(), variant: data.variant })
      } else if (event === 'error') fail(new ApiError(500, data.code))
    })
    contentBox.value?.clear()
  } catch (e) {
    fail(e)
  } finally {
    revisingContent.value = false
  }
}

// Accepting saves each proposed piece through the normal edit, marked as Claude's writing.
async function acceptContent(key: string) {
  busy.value = `accept|${key}`
  try {
    for (const p of proposals[key]!.pieces) {
      campaign.value = await api.put<Campaign>(`/t/${tenant}/campaigns/${id}/content/${p.channel}/${p.language}/${p.variant}`, {
        fields: p.fields,
        version: campaign.value!.version,
        from_revision: true,
      })
    }
    delete proposals[key]
  } catch (e) {
    fail(e)
    await load()
  } finally {
    busy.value = ''
  }
}

async function savePiece(p: Piece, fields: Record<string, string>) {
  try {
    campaign.value = await api.put<Campaign>(`/t/${tenant}/campaigns/${id}/content/${p.channel}/${p.language}/${p.variant}`, {
      fields,
      version: campaign.value!.version,
    })
  } catch (e) {
    fail(e)
    await load()
  }
}

function ask(action: 'approve' | 'launch' | 'cancel') {
  confirming.value = action
  if (action !== 'cancel' && !settings.value) {
    api.get<Settings>(`/t/${tenant}/settings`).then((s) => (settings.value = s), () => {})
  }
}

async function act(action: 'approve' | 'launch' | 'cancel') {
  busy.value = action
  try {
    const c = await api.post<Campaign>(`/t/${tenant}/campaigns/${id}/${action}`, { version: campaign.value!.version }, { 'Idempotency-Key': idempotencyKey() })
    campaign.value = c
    confirming.value = null
    if (action === 'launch') router.push(`/t/${tenant}/campaigns/${id}/live`)
    // The approve button is gone; focus moves to the step that replaced it.
    if (action === 'approve') nextTick(() => approvedHeading.value?.focus())
  } catch (e) {
    confirming.value = null
    fail(e)
    await load()
  } finally {
    busy.value = ''
  }
}

onMounted(load)
</script>

<template>
  <UDashboardPanel>
    <template #header>
      <UDashboardNavbar :title="campaign?.name || t('campaigns.untitled')">
        <template #leading>
          <UButton icon="i-lucide-arrow-left" variant="ghost" color="neutral" :to="`/t/${tenant}/campaigns`" :aria-label="t('common.back')" />
        </template>
        <template #trailing>
          <StatusBadge v-if="campaign" kind="campaign" :value="campaign.status" />
        </template>
        <template #right>
          <UButton v-if="writable && campaign?.plan && !hasContent" icon="i-lucide-sparkles" :loading="generating" :label="t('campaign.write_all')" @click="generate()" />
          <template v-if="campaign && can(tenant, 'launch')">
            <UButton v-if="campaign.status === 'ready'" icon="i-lucide-badge-check" :label="t('campaign.review_approve')" @click="ask('approve')" />
            <!-- On narrow screens the icon stands alone, so the campaign name keeps its room. -->
            <UButton
              v-if="writable" variant="ghost" color="neutral" icon="i-lucide-ban" :label="t('campaign.cancel')" :aria-label="t('campaign.cancel')"
              :ui="{ label: 'hidden sm:inline' }" @click="ask('cancel')"
            />
          </template>
        </template>
      </UDashboardNavbar>
    </template>

    <template #body>
      <p v-if="error" class="text-error" role="alert">{{ t(error) }}</p>
      <div v-else-if="!campaign" class="mx-auto max-w-5xl space-y-4" :aria-label="t('common.loading')">
        <USkeleton class="h-20 w-full" />
        <div class="grid gap-4 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]"><USkeleton class="h-72" /><USkeleton class="h-72" /></div>
        <USkeleton class="h-48 w-full" />
      </div>
      <div v-else class="mx-auto max-w-5xl space-y-4">
        <p class="sr-only" aria-live="polite">{{ announce }}</p>
        <section v-if="campaign.status === 'approved'" class="rounded border border-primary/40 bg-primary/5 p-5">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 ref="approvedHeading" tabindex="-1" class="flex items-center gap-1.5 text-[15px] font-semibold text-highlighted outline-none">
                <UIcon name="i-lucide-badge-check" class="size-4 text-primary" />{{ t('launch.approved') }}
              </h2>
              <p class="mt-1 text-[13px] text-toned">
                {{ campaign.approved_at ? t('launch.approved_at', { at: d(new Date(campaign.approved_at), 'short') }) : '' }}
                {{ messages !== null ? t('launch.next', { n: n(messages, 'integer') }) : t('launch.next_unknown') }}
              </p>
            </div>
            <UButton
              v-if="can(tenant, 'launch')" icon="i-lucide-send"
              :label="campaign.plan?.schedule ? t('launch.schedule_button') : t('launch.send_button')" @click="ask('launch')"
            />
          </div>
        </section>
        <section class="rounded border border-default bg-default p-5">
          <h2 class="panel-title mb-2">{{ t('campaign.brief') }}</h2>
          <p class="whitespace-pre-line text-[13px] text-toned">{{ campaign.brief }}</p>
        </section>

        <div v-if="!campaign.plan" class="rounded border border-warning/30 bg-warning/5 p-4 text-[13px]" role="status">
          {{ t('campaign.no_plan') }}
        </div>

        <div v-else class="grid gap-4 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
          <section class="rounded border border-default bg-default p-5">
            <div class="mb-3 flex items-center justify-between">
              <h2 class="panel-title">{{ t('campaign.plan') }}</h2>
              <UButton v-if="writable && !editingRule" size="xs" variant="ghost" icon="i-lucide-pencil" :label="t('campaign.edit_segment')" @click="editRule" />
            </div>
            <div class="space-y-2">
              <div class="kv"><span class="text-muted">{{ t('campaign.channels') }}</span><span class="kv-leader" /><span>{{ channelsText(campaign.plan, t) }}</span></div>
              <div class="kv"><span class="text-muted">{{ t('campaign.languages') }}</span><span class="kv-leader" /><span>{{ campaign.languages.map((l) => l.toUpperCase()).join(', ') }}</span></div>
              <div class="kv"><span class="text-muted">{{ t('campaign.when') }}</span><span class="kv-leader" /><span>{{ campaign.plan.schedule ? d(new Date(campaign.plan.schedule.send_at), 'short') : t('campaign.on_approval') }}</span></div>
              <div class="kv"><span class="text-muted">{{ t('campaign.tone') }}</span><span class="kv-leader" /><span>{{ campaign.plan.tone }}</span></div>
              <div v-if="campaign.plan.campaign_vars.discount" class="kv"><span class="text-muted">{{ t('campaign.discount') }}</span><span class="kv-leader" /><span class="num">{{ n(campaign.plan.campaign_vars.discount / 100, 'percent') }}</span></div>
              <div v-if="campaign.plan.campaign_vars.coupon_code" class="kv"><span class="text-muted">{{ t('campaign.coupon') }}</span><span class="kv-leader" /><span class="font-mono">{{ campaign.plan.campaign_vars.coupon_code }}</span></div>
              <div v-for="v in campaign.plan.variants" :key="v.key" class="kv">
                <span class="text-muted">{{ t('campaign.variant', { key: v.key }) }}</span><span class="kv-leader" /><span>{{ v.angle }} · <span class="num">{{ n(v.weight / 100, 'percent') }}</span></span>
              </div>
            </div>

            <h3 class="panel-title mb-2 mt-5">{{ t('campaign.segment') }}</h3>
            <div v-if="!editingRule"><RuleView :rule="campaign.plan.segment" /></div>
            <div v-else class="space-y-2">
              <UTextarea v-model="ruleText" :rows="10" class="w-full font-mono text-[12px]" :aria-label="t('campaign.segment')" />
              <ProblemList :problems="planProblems" />
              <div class="flex gap-2">
                <UButton size="sm" :loading="busy === 'plan'" :label="t('common.save')" @click="saveRule" />
                <UButton size="sm" variant="ghost" color="neutral" :label="t('common.cancel')" @click="editingRule = false" />
              </div>
            </div>

            <div v-if="campaign.plan.assumptions.length" class="mt-5">
              <h3 class="panel-title mb-2">{{ t('campaign.assumptions') }}</h3>
              <ul class="list-disc space-y-1 ps-5 text-[13px] text-toned"><li v-for="(a, i) in campaign.plan.assumptions" :key="i">{{ a }}</li></ul>
            </div>
            <div v-if="campaign.plan.unsupported.length" class="mt-4 rounded border border-warning/30 bg-warning/5 p-3">
              <h3 class="panel-title mb-2">{{ t('campaign.unsupported') }}</h3>
              <ul class="list-disc space-y-1 ps-5 text-[13px]"><li v-for="(a, i) in campaign.plan.unsupported" :key="i">{{ a }}</li></ul>
            </div>
          </section>

          <section class="rounded border border-default bg-default">
            <h2 class="panel-title px-5 pt-5">{{ t('campaign.reach') }}</h2>
            <div v-if="reach && fallback" class="mt-2 grid grid-cols-2 divide-default border-y border-default sm:grid-cols-4 sm:divide-x">
              <div class="px-4 py-3"><div class="text-[12px] text-muted">{{ t('campaign.matching') }}</div><div class="num text-2xl font-semibold">{{ n(reach.total, 'integer') }}</div></div>
              <div class="px-4 py-3"><div class="text-[12px] text-muted">{{ t(`channel.${fallback.first}`) }}</div><div class="num text-2xl font-semibold">{{ n(fallback.onFirst, 'integer') }}</div></div>
              <div class="px-4 py-3"><div class="text-[12px] text-muted">{{ t('campaign.reach_fallback', { channel: t(`channel.${fallback.second}`) }) }}</div><div class="num text-2xl font-semibold">{{ n(fallback.onSecond, 'integer') }}</div></div>
              <div class="px-4 py-3"><div class="text-[12px] text-muted">{{ t('campaign.reach_unreachable') }}</div><div class="num text-2xl font-semibold">{{ n(fallback.none, 'integer') }}</div></div>
            </div>
            <div v-else-if="reach" class="mt-2 grid grid-cols-3 divide-x divide-default border-y border-default">
              <div class="px-4 py-3"><div class="text-[12px] text-muted">{{ t('campaign.matching') }}</div><div class="num text-2xl font-semibold">{{ n(reach.total, 'integer') }}</div></div>
              <div class="px-4 py-3"><div class="text-[12px] text-muted">{{ t('channel.sms') }}</div><div class="num text-2xl font-semibold">{{ n(reach.sms, 'integer') }}</div></div>
              <div class="px-4 py-3"><div class="text-[12px] text-muted">{{ t('channel.email') }}</div><div class="num text-2xl font-semibold">{{ n(reach.email, 'integer') }}</div></div>
            </div>
            <USkeleton v-else class="mx-5 my-3 h-16" />
            <div v-if="reach" class="space-y-2 p-5">
              <p class="text-[12px] text-muted">{{ fallback ? t('campaign.reach_fallback_note', { first: t(`channel.${fallback.first}`), second: t(`channel.${fallback.second}`) }) : t('campaign.reach_note') }}</p>
              <p class="text-[12px] text-muted">{{ t('send.counted_at', { at: d(new Date(reach.as_of), 'short') }) }}</p>
              <div v-for="(count, lang) in reach.by_language" :key="lang" class="kv"><span class="text-muted">{{ String(lang).toUpperCase() }}</span><span class="kv-leader" /><span class="num">{{ n(count, 'integer') }}</span></div>
              <h3 class="panel-title mb-1 mt-4">{{ t('campaign.samples') }}</h3>
              <ul class="text-[13px]"><li v-for="s in reach.samples.slice(0, 6)" :key="s.customer_id">{{ s.first_name }} · {{ s.city }} · {{ s.language.toUpperCase() }}</li></ul>
              <p v-if="reach.total === 0" class="text-[13px] text-warning">{{ t('campaign.reach_empty') }}</p>
            </div>
          </section>
        </div>

        <section v-if="campaign.plan && writable" class="space-y-3 rounded border border-default bg-default p-5">
          <h2 class="panel-title">{{ t('revise.plan_title') }}</h2>
          <RevisionBox ref="planBox" :placeholder="t('revise.plan_placeholder')" :busy="busy === 'revise_plan'" @submit="proposePlan" />
          <PlanProposal
            v-if="planProposal" :before="campaign.plan" :after="planProposal.plan" :changes="planProposal.changes"
            :reach-before="reach" :reach-after="proposalReach" :busy="busy === 'accept_plan'"
            @accept="acceptPlan" @discard="planProposal = null"
          />
        </section>

        <section v-if="campaign.plan" class="rounded border border-default bg-default">
          <div class="flex flex-wrap items-center justify-between gap-3 border-b border-default px-5 py-3">
            <div>
              <h2 class="panel-title">{{ t('campaign.content') }}</h2>
              <p v-if="campaign.content_stale" class="mt-1 text-[12px] text-warning">{{ t('campaign.content_stale') }}</p>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <div v-if="hasContent" class="flex rounded border border-default p-0.5" role="group" :aria-label="t('content.view')">
                <UButton
                  v-for="v in (['received', 'template'] as const)" :key="v" size="xs" :variant="view === v ? 'soft' : 'ghost'" :color="view === v ? 'primary' : 'neutral'"
                  :label="t(`content.view_${v}`)" :aria-pressed="view === v" @click="view = v"
                />
              </div>
              <!-- Writing the first time is the page's next step, in the header; rewriting stays here. -->
              <UButton
                v-if="writable && hasContent" variant="soft" icon="i-lucide-sparkles" :loading="generating"
                :label="t('campaign.rewrite_all')" @click="generate()"
              />
            </div>
          </div>
          <p v-if="hasContent && view === 'received'" class="border-b border-default px-5 py-2 text-[12px] text-muted">{{ t('content.received_note') }}</p>
          <div v-if="writable && campaign.pieces.some((p) => Object.keys(p.fields).length)" class="flex flex-wrap items-start gap-2 border-b border-default px-5 py-3">
            <USelect v-model="contentScope" :items="scopeItems" class="w-48" :aria-label="t('revise.content_scope')" />
            <RevisionBox ref="contentBox" class="min-w-64 flex-1" :placeholder="t('revise.content_placeholder')" :busy="revisingContent" @submit="proposeContent" />
          </div>
          <div class="divide-y divide-default">
            <div v-for="row in rows" :key="row.lang + row.variant.key" class="p-5">
              <div class="mb-3 flex items-center justify-between">
                <h3 class="text-[13px] font-semibold text-highlighted">{{ row.lang.toUpperCase() }} · {{ t('campaign.variant', { key: row.variant.key }) }} <span class="font-normal text-muted">— {{ row.variant.angle }}</span></h3>
                <UButton v-if="writable" size="xs" variant="ghost" icon="i-lucide-refresh-cw" :disabled="generating" :label="t('campaign.rewrite')" @click="generate({ language: row.lang, variant: row.variant.key })" />
              </div>
              <div class="grid gap-3 lg:grid-cols-2">
                <PieceCard
                  v-for="p in row.pieces" :key="p.channel" :piece="p" :editable="!!writable && !generating" :received="view === 'received'"
                  :streaming="streams[`${row.lang}|${row.variant.key}`] !== undefined ? (parsed[`${row.lang}|${row.variant.key}`]?.[p.channel] ?? {}) : undefined"
                  @save="(f) => savePiece(p, f)"
                />
              </div>
              <div v-if="revStreams[`${row.lang}|${row.variant.key}`] !== undefined" class="mt-3 rounded border border-primary/40 bg-primary/5 p-3">
                <h4 class="panel-title mb-2 flex items-center gap-1.5"><UIcon name="i-lucide-sparkles" class="size-3.5" />{{ t('revise.proposing') }}</h4>
                <div class="grid gap-3 lg:grid-cols-2">
                  <PieceCard v-for="p in row.pieces" :key="p.channel" :piece="p" :editable="false" :streaming="parsedRev[`${row.lang}|${row.variant.key}`]?.[p.channel] ?? {}" />
                </div>
              </div>
              <div v-if="proposals[`${row.lang}|${row.variant.key}`]" class="mt-3 rounded border border-primary/40 bg-primary/5 p-3">
                <div class="mb-2 flex items-center justify-between gap-2">
                  <h4 class="panel-title flex items-center gap-1.5"><UIcon name="i-lucide-sparkles" class="size-3.5" />{{ t('revise.proposed_content') }}</h4>
                  <div v-if="proposals[`${row.lang}|${row.variant.key}`]!.pieces.length" class="flex gap-2">
                    <UButton size="xs" icon="i-lucide-check" :loading="busy === `accept|${row.lang}|${row.variant.key}`" :label="t('revise.accept')" @click="acceptContent(`${row.lang}|${row.variant.key}`)" />
                    <UButton size="xs" variant="ghost" color="neutral" :label="t('revise.discard')" @click="delete proposals[`${row.lang}|${row.variant.key}`]" />
                  </div>
                </div>
                <p v-if="proposals[`${row.lang}|${row.variant.key}`]!.code" class="text-[13px] text-error" role="alert">{{ t(`error.${proposals[`${row.lang}|${row.variant.key}`]!.code}`) }}</p>
                <div class="grid gap-3 lg:grid-cols-2">
                  <PieceCard v-for="p in proposals[`${row.lang}|${row.variant.key}`]!.pieces" :key="p.channel" :piece="p" :editable="false" :received="false" />
                </div>
              </div>
            </div>
          </div>
        </section>
      </div>

      <ConfirmDialog
        v-if="campaign?.plan" v-model:open="confirmOpen"
        :title="confirming === 'approve' ? t('approve.title') : confirming === 'launch' ? t('launch.title') : t('cancel.title')"
        :description="confirming === 'approve' ? t('approve.description') : confirming === 'launch' ? t('launch.description') : t('cancel.description')"
        :confirm-label="confirming === 'approve' ? t('campaign.approve') : confirming === 'launch' ? (campaign.plan.schedule ? t('campaign.schedule') : t('campaign.launch')) : t('campaign.cancel')"
        :color="confirming === 'cancel' ? 'error' : 'primary'"
        :icon="confirming === 'approve' ? 'i-lucide-badge-check' : confirming === 'launch' ? 'i-lucide-send' : 'i-lucide-ban'"
        :busy="busy === confirming"
        @confirm="act(confirming!)"
      >
        <SendSummary v-if="confirming !== 'cancel'" :campaign="campaign" :reach="reach" :settings="settings" />
      </ConfirmDialog>
    </template>
  </UDashboardPanel>
</template>
