<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ kind: 'campaign' | 'piece' | 'dispatch' | 'message' | 'breaker'; value: string; size?: 'sm' | 'md' }>()
const { t } = useI18n()

type Color = 'neutral' | 'primary' | 'success' | 'warning' | 'error' | 'info'
const meta: Record<string, { color: Color; icon: string }> = {
  draft: { color: 'neutral', icon: 'i-lucide-pencil' },
  ready: { color: 'info', icon: 'i-lucide-circle-check' },
  approved: { color: 'primary', icon: 'i-lucide-badge-check' },
  launched: { color: 'success', icon: 'i-lucide-send' },
  cancelled: { color: 'neutral', icon: 'i-lucide-ban' },
  pending: { color: 'neutral', icon: 'i-lucide-circle-dashed' },
  generating: { color: 'primary', icon: 'i-lucide-loader' },
  valid: { color: 'success', icon: 'i-lucide-check' },
  invalid: { color: 'error', icon: 'i-lucide-triangle-alert' },
  failed: { color: 'error', icon: 'i-lucide-x' },
  stale: { color: 'warning', icon: 'i-lucide-history' },
  scheduled: { color: 'info', icon: 'i-lucide-clock' },
  freezing: { color: 'primary', icon: 'i-lucide-snowflake' },
  sending: { color: 'primary', icon: 'i-lucide-send' },
  paused: { color: 'warning', icon: 'i-lucide-pause' },
  completed: { color: 'success', icon: 'i-lucide-flag' },
  queued: { color: 'neutral', icon: 'i-lucide-list' },
  sent: { color: 'info', icon: 'i-lucide-send' },
  retrying: { color: 'warning', icon: 'i-lucide-rotate-cw' },
  dead: { color: 'error', icon: 'i-lucide-skull' },
  skipped: { color: 'neutral', icon: 'i-lucide-skip-forward' },
  delivered: { color: 'success', icon: 'i-lucide-check-check' },
  undelivered: { color: 'error', icon: 'i-lucide-mail-x' },
  closed: { color: 'success', icon: 'i-lucide-circle-check' },
  open: { color: 'error', icon: 'i-lucide-circle-slash' },
  half_open: { color: 'warning', icon: 'i-lucide-circle-dot' },
}
const m = computed(() => meta[props.value] ?? { color: 'neutral' as Color, icon: 'i-lucide-circle' })
</script>

<template>
  <UBadge :label="t(`status.${props.value}`)" :icon="m.icon" :color="m.color" variant="subtle" :size="props.size ?? 'md'" />
</template>
