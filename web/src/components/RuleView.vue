<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineOptions({ name: 'RuleView' })
const props = defineProps<{ rule: any; depth?: number }>()
const { t, te } = useI18n()

function field(name: string) {
  return te(`field.${name}`) ? t(`field.${name}`) : name
}
function value(c: any) {
  const v = c.value
  if (v === undefined) return ''
  if (Array.isArray(v)) return v.join(', ')
  if (typeof v === 'object' && 'amount' in v) return t(`unit.${v.unit}`, { n: v.amount }, v.amount)
  if (typeof v === 'object' && 'min' in v) return `${v.min} – ${v.max}`
  if (typeof v === 'boolean') return v ? t('common.yes') : t('common.no')
  return String(v)
}
</script>

<template>
  <div class="space-y-1.5" :class="(props.depth ?? 0) > 0 ? 'border-s-2 border-default ps-3' : ''">
    <div v-if="(props.depth ?? 0) > 0 || rule.op !== 'and'" class="text-[11px] font-bold uppercase tracking-wider text-toned">
      {{ t(`op.${rule.op}`) }}
    </div>
    <template v-for="(c, i) in rule.conditions" :key="i">
      <RuleView v-if="c.op" :rule="c" :depth="(props.depth ?? 0) + 1" />
      <div v-else class="flex flex-wrap items-baseline gap-1.5 text-[13px]">
        <span class="font-semibold text-highlighted">{{ field(c.field) }}</span>
        <span class="text-muted">{{ t(`operator.${c.operator}`) }}</span>
        <span class="rounded bg-elevated px-1.5 font-mono text-[12px]">{{ value(c) }}</span>
        <span v-if="c.within" class="text-muted">
          {{ t('rule.within', { window: t(`unit.${c.within.unit}`, { n: c.within.amount }, c.within.amount) }) }}
        </span>
      </div>
    </template>
  </div>
</template>
