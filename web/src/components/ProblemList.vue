<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Problem } from '../api/client'

defineProps<{ problems: Problem[] }>()
const { t, te } = useI18n()

// Problems come as codes with params; the server's English text is never shown (DECISIONS.md, 33).
function text(p: Problem) {
  const key = `problem.${p.code}`
  return te(key) ? t(key, p.params ?? {}) : t('problem.unknown', { code: p.code })
}
</script>

<template>
  <ul v-if="problems.length" class="space-y-1 text-[13px] text-error" role="list">
    <li v-for="(p, i) in problems" :key="i" class="flex gap-1.5">
      <UIcon name="i-lucide-triangle-alert" class="mt-0.5 size-3.5 shrink-0" />
      <span>
        <span v-if="p.path" class="font-mono text-[12px] text-muted">{{ p.path }}</span>
        {{ text(p) }}
      </span>
    </li>
  </ul>
</template>
