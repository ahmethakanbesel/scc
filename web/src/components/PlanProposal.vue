<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Plan, Reach } from '../api/client'
import { channelsText } from '../plan'
import RuleView from './RuleView.vue'

const props = defineProps<{ before: Plan; after: Plan; changes: string[]; reachBefore: Reach | null; reachAfter: Reach | null; busy: boolean }>()
defineEmits<{ accept: []; discard: [] }>()
const { t, n, d } = useI18n()

const same = (a: unknown, b: unknown) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null)
const percent = (v?: number) => (v === undefined ? '—' : n(v / 100, 'percent'))
const variants = (p: Plan) => p.variants.map((v) => `${v.key} ${v.angle} ${n(v.weight / 100, 'percent')}`).join(' · ')

// Only the fields that differ, as before → after.
const rows = computed(() => {
  const a = props.before
  const b = props.after
  const all = [
    { key: 'channels', before: channelsText(a, t), after: channelsText(b, t), changed: !same(a.channels, b.channels) || (a.channel_mode ?? 'all') !== (b.channel_mode ?? 'all') },
    { key: 'when', before: a.schedule ? d(new Date(a.schedule.send_at), 'short') : t('campaign.on_approval'), after: b.schedule ? d(new Date(b.schedule.send_at), 'short') : t('campaign.on_approval'), changed: !same(a.schedule, b.schedule) },
    { key: 'tone', before: a.tone, after: b.tone, changed: a.tone !== b.tone },
    { key: 'discount', before: percent(a.campaign_vars.discount), after: percent(b.campaign_vars.discount), changed: a.campaign_vars.discount !== b.campaign_vars.discount },
    { key: 'coupon', before: a.campaign_vars.coupon_code || '—', after: b.campaign_vars.coupon_code || '—', changed: (a.campaign_vars.coupon_code ?? '') !== (b.campaign_vars.coupon_code ?? '') },
    { key: 'variants', before: variants(a), after: variants(b), changed: !same(a.variants, b.variants) },
  ]
  return all.filter((r) => r.changed)
})
const segmentChanged = computed(() => !same(props.before.segment, props.after.segment))
// What accepting does to the content (DECISIONS.md, 38).
const contentEffect = computed(() => {
  const a = props.before
  const b = props.after
  if (a.tone !== b.tone || !same(a.campaign_vars, b.campaign_vars)) return 'all'
  const angles = new Map(a.variants.map((v) => [v.key, v.angle]))
  if (b.variants.some((v) => angles.has(v.key) && angles.get(v.key) !== v.angle)) return 'some'
  if (b.variants.some((v) => !angles.has(v.key)) || b.channels.some((c) => !a.channels.includes(c))) return 'new'
  return 'none'
})
const added = computed(() => props.after.unsupported.filter((u) => !props.before.unsupported.includes(u)))
</script>

<template>
  <section class="rounded border border-primary/40 bg-primary/5 p-4" aria-live="polite">
    <div class="mb-3 flex items-center justify-between gap-2">
      <h3 class="panel-title flex items-center gap-1.5"><UIcon name="i-lucide-sparkles" class="size-3.5" />{{ t('revise.proposal') }}</h3>
      <div class="flex gap-2">
        <UButton size="sm" icon="i-lucide-check" :loading="busy" :label="t('revise.accept')" @click="$emit('accept')" />
        <UButton size="sm" variant="ghost" color="neutral" :disabled="busy" :label="t('revise.discard')" @click="$emit('discard')" />
      </div>
    </div>

    <ul class="mb-3 list-disc space-y-1 ps-5 text-[13px]"><li v-for="(c, i) in changes" :key="i">{{ c }}</li></ul>

    <table v-if="rows.length" class="mb-3 w-full max-w-3xl text-[13px]">
      <thead class="text-start text-[11px] uppercase tracking-wider text-muted">
        <tr><th class="pb-1 text-start font-bold" /><th class="pb-1 text-start font-bold">{{ t('revise.before') }}</th><th class="pb-1 text-start font-bold">{{ t('revise.after') }}</th></tr>
      </thead>
      <tbody>
        <tr v-for="r in rows" :key="r.key" class="border-t border-default align-top">
          <th class="py-1.5 pe-3 text-start font-normal text-muted">{{ t(`campaign.${r.key}`) }}</th>
          <td class="py-1.5 pe-3 text-muted line-through decoration-muted/60">{{ r.before }}</td>
          <td class="py-1.5 font-medium text-highlighted">{{ r.after }}</td>
        </tr>
      </tbody>
    </table>

    <div v-if="segmentChanged" class="mb-3 grid gap-3 md:grid-cols-2">
      <div>
        <h4 class="mb-1 text-[11px] font-bold uppercase tracking-wider text-muted">{{ t('campaign.segment') }} · {{ t('revise.before') }}</h4>
        <div class="opacity-70"><RuleView :rule="before.segment" /></div>
      </div>
      <div>
        <h4 class="mb-1 text-[11px] font-bold uppercase tracking-wider text-muted">{{ t('campaign.segment') }} · {{ t('revise.after') }}</h4>
        <RuleView :rule="after.segment" />
      </div>
    </div>
    <p v-if="segmentChanged && reachBefore" class="mb-3 text-[13px]">
      {{ t('revise.reach') }}:
      <span class="num text-muted">{{ n(reachBefore.total, 'integer') }}</span> →
      <span v-if="reachAfter" class="num font-semibold" :class="reachAfter.total === 0 ? 'text-warning' : 'text-highlighted'">{{ n(reachAfter.total, 'integer') }}</span>
      <USkeleton v-else class="inline-block h-3 w-12 align-middle" />
    </p>

    <p v-if="!rows.length && !segmentChanged" class="mb-3 text-[13px] text-muted">{{ t('revise.no_change') }}</p>
    <div v-if="added.length" class="mb-3 rounded border border-warning/30 bg-warning/5 p-3">
      <h4 class="panel-title mb-1">{{ t('campaign.unsupported') }}</h4>
      <ul class="list-disc space-y-1 ps-5 text-[13px]"><li v-for="(a, i) in added" :key="i">{{ a }}</li></ul>
    </div>
    <p class="text-[12px] text-muted">{{ t(`revise.effect_${contentEffect}`) }}</p>
  </section>
</template>
