<script setup lang="ts">
defineProps<{ label: string; value: string | number; note?: string; tone?: 'error' | 'warning' | 'success' }>()
</script>

<template>
  <!-- The tone colours the value; the note explains the number and stays neutral. -->
  <div class="min-w-0 bg-default px-4 py-3">
    <div class="text-[12px] leading-4 text-muted">{{ label }}</div>
    <div class="num mt-1 text-2xl font-semibold leading-8" :class="tone ? `text-${tone}` : 'text-highlighted'">{{ value }}</div>
    <div v-if="note" class="text-[12px] leading-4 text-muted">{{ note }}</div>
  </div>
</template>
