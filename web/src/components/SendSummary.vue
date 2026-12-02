<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Campaign, Reach, Settings } from '../api/client'
import { expectedMessages, fallbackReach } from '../plan'

// What a send will do, gathered in one place for the approval and launch decisions: audience,
// channels, timing, quiet hours, variants and checks. Every number comes from the API.
const props = defineProps<{ campaign: Campaign; reach: Reach | null; settings: Settings | null }>()
const { t, n, d } = useI18n()

const plan = computed(() => props.campaign.plan!)
const fallback = computed(() => (props.reach ? fallbackReach(plan.value, props.reach) : null))
const messages = computed(() => (props.reach ? expectedMessages(plan.value, props.reach) : null))
const reachable = computed(() => {
  const r = props.reach
  if (!r) return null
  if (fallback.value) return fallback.value.onFirst + fallback.value.onSecond
  return Math.max(...plan.value.channels.map((c) => r[c]))
})
// Fewer than half of the matching customers can be reached on any channel of the plan.
const lowReach = computed(() => props.reach && reachable.value !== null && props.reach.total > 0 && reachable.value < props.reach.total / 2)
const passing = computed(() => props.campaign.pieces.filter((p) => p.status === 'valid').length)
const quiet = computed(() => (props.settings?.quiet_hours_start && props.settings.quiet_hours_end ? props.settings : null))
</script>

<template>
  <div class="space-y-2">
    <template v-if="reach">
      <div class="kv"><span class="text-muted">{{ t('send.matching') }}</span><span class="kv-leader" /><span class="num">{{ n(reach.total, 'integer') }}</span></div>
      <template v-if="fallback">
        <div class="kv"><span class="text-muted">{{ t(`channel.${fallback.first}`) }}</span><span class="kv-leader" /><span class="num">{{ n(fallback.onFirst, 'integer') }}</span></div>
        <div class="kv"><span class="text-muted">{{ t('campaign.reach_fallback', { channel: t(`channel.${fallback.second}`) }) }}</span><span class="kv-leader" /><span class="num">{{ n(fallback.onSecond, 'integer') }}</span></div>
        <div class="kv"><span class="text-muted">{{ t('campaign.reach_unreachable') }}</span><span class="kv-leader" /><span class="num">{{ n(fallback.none, 'integer') }}</span></div>
      </template>
      <template v-else>
        <div v-for="ch in plan.channels" :key="ch" class="kv">
          <span class="text-muted">{{ t('send.reachable_on', { channel: t(`channel.${ch}`) }) }}</span><span class="kv-leader" /><span class="num">{{ n(reach[ch], 'integer') }}</span>
        </div>
      </template>
      <div class="kv font-semibold"><span>{{ t('send.messages') }}</span><span class="kv-leader" /><span class="num">{{ n(messages ?? 0, 'integer') }}</span></div>
      <p v-if="lowReach" class="flex items-start gap-1.5 text-[13px] text-warning">
        <UIcon name="i-lucide-triangle-alert" class="mt-0.5 size-4 shrink-0" />{{ t('send.low_reach', { reachable: n(reachable ?? 0, 'integer'), total: n(reach.total, 'integer') }) }}
      </p>
      <p class="text-[12px] text-muted">{{ t('send.counted_at', { at: d(new Date(reach.as_of), 'short') }) }}</p>
    </template>
    <p v-else class="text-[13px] text-warning">{{ t('send.no_reach') }}</p>

    <div class="kv pt-2"><span class="text-muted">{{ t('send.when') }}</span><span class="kv-leader" /><span>{{ plan.schedule ? d(new Date(plan.schedule.send_at), 'short') : t('campaign.on_approval') }}</span></div>
    <div class="kv">
      <span class="text-muted">{{ t('send.quiet_hours') }}</span><span class="kv-leader" />
      <span>{{ quiet ? t('send.quiet_window', { start: quiet.quiet_hours_start, end: quiet.quiet_hours_end }) : settings ? t('send.no_quiet') : '—' }}</span>
    </div>
    <div class="kv"><span class="text-muted">{{ t('campaign.languages') }}</span><span class="kv-leader" /><span>{{ campaign.languages.map((l) => l.toUpperCase()).join(', ') }}</span></div>
    <div v-for="v in plan.variants" :key="v.key" class="kv">
      <span class="text-muted">{{ t('campaign.variant', { key: v.key }) }}</span><span class="kv-leader" /><span>{{ v.angle }} · <span class="num">{{ n(v.weight / 100, 'percent') }}</span></span>
    </div>
    <p class="flex items-center gap-1.5 pt-2 text-[13px]" :class="passing === campaign.pieces.length ? 'text-success' : 'text-warning'">
      <UIcon :name="passing === campaign.pieces.length ? 'i-lucide-circle-check' : 'i-lucide-triangle-alert'" class="size-4 shrink-0" />
      {{ t('send.checks', { passing: n(passing, 'integer'), total: n(campaign.pieces.length, 'integer') }) }}
    </p>
  </div>
</template>
