<script setup lang="ts">
import { computed } from 'vue'

// Shows content with {{ placeholders }} as mono chips.
const props = defineProps<{ text: string }>()
const parts = computed(() => props.text.split(/(\{\{[^}]*\}\})/g).filter(Boolean))
</script>

<template>
  <span class="whitespace-pre-line">
    <template v-for="(p, i) in parts" :key="i">
      <code v-if="p.startsWith('{{')" class="rounded bg-scc-50 px-1 font-mono text-[12px] text-scc-800">{{ p.replace(/^\{\{\s*|\s*\}\}$/g, '') }}</code>
      <template v-else>{{ p }}</template>
    </template>
  </span>
</template>
