<script setup lang="ts">
defineProps<{ label: string; value: string | number; note?: string; tone?: 'error' | 'warning' | 'success' }>()
</script>

<template>
  <div class="min-w-0 px-4 py-3">
    <div class="text-[12px] leading-4 text-muted">{{ label }}</div>
    <div class="num mt-1 text-2xl font-semibold leading-8 text-highlighted">{{ value }}</div>
    <div v-if="note" class="text-[12px] leading-4" :class="tone ? `text-${tone}` : 'text-muted'">{{ note }}</div>
  </div>
</template>
