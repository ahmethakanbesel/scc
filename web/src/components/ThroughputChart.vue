<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

// Messages sent per second, per channel. Seconds without sends count as zero.
const props = defineProps<{ points: { at: string; channel: string; sent: number }[]; channels: string[] }>()
const { t, d, n } = useI18n()

const W = 720
const H = 240
const m = { l: 36, r: 12, t: 12, b: 24 }
const colors: Record<string, string> = { sms: 'var(--color-series-sms)', email: 'var(--color-series-email)' }

const series = computed(() => {
  const times = props.points.map((p) => Date.parse(p.at))
  if (!times.length) return null
  const t1 = Math.max(...times)
  const t0 = Math.min(Math.min(...times), t1 - 60_000)
  const yMax = Math.max(110, ...props.points.map((p) => p.sent))
  const x = (ms: number) => m.l + ((ms - t0) / Math.max(t1 - t0, 1)) * (W - m.l - m.r)
  const y = (v: number) => m.t + (1 - v / yMax) * (H - m.t - m.b)
  const lines = props.channels.map((ch) => {
    const bySec = new Map(props.points.filter((p) => p.channel === ch).map((p) => [Date.parse(p.at), p.sent]))
    let path = ''
    for (let s = t0; s <= t1; s += 1000) path += `${path ? 'L' : 'M'}${x(s).toFixed(1)},${y(bySec.get(s) ?? 0).toFixed(1)}`
    return { ch, path, peak: Math.max(0, ...bySec.values()) }
  })
  return { lines, yTicks: [0, 50, 100].map((v) => ({ v, y: y(v) })), t0, t1 }
})
</script>

<template>
  <p v-if="!series" class="py-10 text-center text-[13px] text-muted">{{ t('live.no_sends_yet') }}</p>
  <figure v-else>
    <svg :viewBox="`0 0 ${W} ${H}`" class="block h-auto w-full" role="img" :aria-label="t('live.throughput_label')">
      <g v-for="tk in series.yTicks" :key="tk.v">
        <line :x1="m.l" :x2="W - m.r" :y1="tk.y" :y2="tk.y" stroke="var(--ui-border-muted)" />
        <text :x="m.l - 6" :y="tk.y + 4" text-anchor="end" class="fill-current text-[11px] text-muted">{{ tk.v }}</text>
      </g>
      <path v-for="l in series.lines" :key="l.ch" :d="l.path" fill="none" :stroke="colors[l.ch]" stroke-width="2" stroke-linejoin="round" />
      <text :x="m.l" :y="H - 6" class="fill-current text-[11px] text-muted">{{ d(new Date(series.t0), 'time') }}</text>
      <text :x="W - m.r" :y="H - 6" text-anchor="end" class="fill-current text-[11px] text-muted">{{ d(new Date(series.t1), 'time') }}</text>
    </svg>
    <figcaption class="mt-2 flex gap-4 text-[12px] text-muted">
      <span v-for="l in series.lines" :key="l.ch" class="flex items-center gap-1.5">
        <span class="inline-block h-0.5 w-4" :style="{ background: colors[l.ch] }" />
        {{ t(`channel.${l.ch}`) }} · {{ t('live.peak', { n: n(l.peak, 'integer') }) }}
      </span>
    </figcaption>
  </figure>
</template>
