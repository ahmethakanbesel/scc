<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

// Messages sent per second, per channel. Seconds without sends between the first and the last send count
// as zero; nothing is drawn before the first send or after the last one.
const props = defineProps<{ points: { at: string; channel: string; sent: number }[]; channels: string[]; live?: boolean }>()
const { t, d, n } = useI18n()

// Drawn in real pixels (measured), so text and strokes keep their size at any panel width.
const H = 220
const m = { l: 32, r: 8, t: 10, b: 24 }
const SEC = 1000
const MIN_LIVE_SPAN = 60 * SEC
const colors: Record<string, string> = { sms: 'var(--color-series-sms)', email: 'var(--color-series-email)' }

const box = ref<HTMLElement | null>(null)
const W = ref(720)
let ro: ResizeObserver | null = null
// The box exists only once there is something to draw, often after mounting, so observe it when it
// appears rather than on mount.
watch(box, (el) => {
  ro?.disconnect()
  ro = null
  if (!el || typeof ResizeObserver === 'undefined') return
  W.value = Math.max(240, Math.round(el.getBoundingClientRect().width))
  ro = new ResizeObserver(([e]) => { if (e) W.value = Math.max(240, Math.round(e.contentRect.width)) })
  ro.observe(el)
})
onUnmounted(() => ro?.disconnect())

function niceStep(raw: number, steps: number[]) {
  const mag = 10 ** Math.floor(Math.log10(raw))
  return (steps.find((s) => s * mag >= raw) ?? 10) * mag
}
const timeSteps = [5, 10, 15, 30, 60, 120, 300, 600].map((s) => s * SEC)

const chart = computed(() => {
  if (!props.points.length) return null
  const bySec = new Map(props.channels.map((ch) => [ch, new Map<number, number>()]))
  let first = Infinity
  let last = -Infinity
  for (const p of props.points) {
    const at = Date.parse(p.at)
    first = Math.min(first, at)
    last = Math.max(last, at)
    bySec.get(p.channel)?.set(at, p.sent)
  }
  // A live send keeps a minute of room ahead of it; a finished one fills the width.
  const t0 = first
  const t1 = props.live ? Math.max(last, first + MIN_LIVE_SPAN) : Math.max(last, first + 10 * SEC)
  const pw = W.value - m.l - m.r
  const ph = H - m.t - m.b
  const x = (ms: number) => m.l + ((ms - t0) / (t1 - t0)) * pw

  const max = Math.max(1, ...props.points.map((p) => p.sent))
  const yStep = Math.max(1, niceStep(max / 4, [1, 2, 2.5, 5, 10]))
  const yMax = Math.ceil((max * 1.05) / yStep) * yStep
  const y = (v: number) => m.t + (1 - v / yMax) * ph
  const yTicks: { v: number; y: number }[] = []
  for (let v = 0; v <= yMax; v += yStep) yTicks.push({ v, y: y(v) })

  const xStep = timeSteps.find((s) => (s / (t1 - t0)) * pw >= 96) ?? timeSteps[timeSteps.length - 1]!
  const xTicks: { at: number; x: number }[] = []
  for (let at = Math.ceil(t0 / xStep) * xStep; at <= t1; at += xStep) xTicks.push({ at, x: x(at) })

  const lines = props.channels.map((ch) => {
    const values = bySec.get(ch)!
    let path = ''
    for (let s = first; s <= last; s += SEC) path += `${path ? 'L' : 'M'}${x(s).toFixed(1)},${y(values.get(s) ?? 0).toFixed(1)}`
    return { ch, path, values, peak: Math.max(0, ...values.values()), total: [...values.values()].reduce((a, v) => a + v, 0) }
  })
  return { lines, yTicks, xTicks, x, y, t0, t1, first, last, pw }
})

// Pointer read-out: the second under the pointer, with each channel's count.
const hover = ref<number | null>(null)
function onMove(e: PointerEvent) {
  const c = chart.value
  if (!c) return
  const rect = (e.currentTarget as SVGElement).getBoundingClientRect()
  const ms = c.t0 + ((e.clientX - rect.left - m.l) / c.pw) * (c.t1 - c.t0)
  const s = Math.round((ms - c.first) / SEC) * SEC + c.first
  hover.value = Math.min(c.last, Math.max(c.first, s))
}
const readout = computed(() => {
  const c = chart.value
  if (!c || hover.value === null) return null
  const at = hover.value
  const px = c.x(at)
  return {
    at,
    x: px,
    flip: px > m.l + c.pw * 0.62,
    rows: c.lines.map((l) => ({ ch: l.ch, v: l.values.get(at) ?? 0, y: c.y(l.values.get(at) ?? 0) })),
  }
})
</script>

<template>
  <p v-if="!chart" class="py-10 text-center text-[13px] text-muted">{{ t('live.no_sends_yet') }}</p>
  <figure v-else>
    <figcaption class="mb-3 flex flex-wrap items-center gap-x-5 gap-y-1 text-[12px]">
      <span v-for="l in chart.lines" :key="l.ch" class="flex items-center gap-2">
        <span class="inline-block h-[3px] w-3.5 rounded-full" :style="{ background: colors[l.ch] }" />
        <span class="text-toned">{{ t(`channel.${l.ch}`) }}</span>
        <span class="text-muted tabular-nums">{{ t('live.peak', { n: n(l.peak, 'integer') }) }}</span>
      </span>
    </figcaption>
    <!-- The chart and its read-out need a pointer; this table carries the same totals for everyone else. -->
    <table class="sr-only">
      <caption>{{ t('live.throughput_label') }}</caption>
      <thead><tr><th scope="col">{{ t('live.channel') }}</th><th scope="col">{{ t('live.sent') }}</th><th scope="col">{{ t('live.peak_label') }}</th></tr></thead>
      <tbody>
        <tr v-for="l in chart.lines" :key="l.ch"><th scope="row">{{ t(`channel.${l.ch}`) }}</th><td>{{ n(l.total, 'integer') }}</td><td>{{ t('live.rate', { n: n(l.peak, 'integer') }) }}</td></tr>
      </tbody>
    </table>
    <div ref="box" class="relative" aria-hidden="true">
      <svg
        :width="W"
        :height="H"
        :viewBox="`0 0 ${W} ${H}`"
        class="block w-full touch-none select-none"
        @pointermove="onMove"
        @pointerleave="hover = null"
      >
        <g class="text-[11px] tabular-nums">
          <g v-for="tk in chart.yTicks" :key="tk.v">
            <line :x1="m.l" :x2="W - m.r" :y1="tk.y" :y2="tk.y" :stroke="tk.v === 0 ? 'var(--ui-border-accented)' : 'var(--ui-border-muted)'" shape-rendering="crispEdges" />
            <text :x="m.l - 8" :y="tk.y" dy="0.32em" text-anchor="end" class="fill-(--ui-text-muted)">{{ n(tk.v, 'integer') }}</text>
          </g>
          <g v-for="tk in chart.xTicks" :key="tk.at">
            <line :x1="tk.x" :x2="tk.x" :y1="H - m.b" :y2="H - m.b + 4" stroke="var(--ui-border-accented)" shape-rendering="crispEdges" />
            <text :x="tk.x" :y="H - 6" :text-anchor="tk.x < m.l + 28 ? 'start' : tk.x > W - m.r - 28 ? 'end' : 'middle'" class="fill-(--ui-text-muted)">{{ d(new Date(tk.at), 'time') }}</text>
          </g>
        </g>
        <path
          v-for="l in chart.lines"
          :key="l.ch"
          :d="l.path"
          fill="none"
          :stroke="colors[l.ch]"
          stroke-width="1.75"
          stroke-linejoin="round"
          stroke-linecap="round"
        />
        <g v-if="readout" aria-hidden="true">
          <line :x1="readout.x" :x2="readout.x" :y1="m.t" :y2="H - m.b" stroke="var(--ui-border-accented)" shape-rendering="crispEdges" />
          <circle v-for="r in readout.rows" :key="r.ch" :cx="readout.x" :cy="r.y" r="3.5" :fill="colors[r.ch]" stroke="var(--ui-bg)" stroke-width="2" />
        </g>
      </svg>
      <div
        v-if="readout"
        aria-hidden="true"
        class="pointer-events-none absolute top-1 min-w-36 rounded border border-default bg-default px-2.5 py-2 text-[12px]"
        :style="{ insetInlineStart: `${readout.x}px`, transform: readout.flip ? 'translateX(calc(-100% - 10px))' : 'translateX(10px)' }"
      >
        <div class="mb-1 text-muted tabular-nums">{{ d(new Date(readout.at), 'clock') }}</div>
        <div v-for="r in readout.rows" :key="r.ch" class="flex items-center gap-2">
          <span class="inline-block size-2 rounded-full" :style="{ background: colors[r.ch] }" />
          <span class="text-toned">{{ t(`channel.${r.ch}`) }}</span>
          <span class="ms-auto ps-3 font-semibold text-highlighted tabular-nums">{{ t('live.rate', { n: n(r.v, 'integer') }) }}</span>
        </div>
      </div>
    </div>
  </figure>
</template>
