<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'

// One instruction in the marketer's words; Claude proposes, nothing is saved until accepted.
defineProps<{ placeholder: string; busy: boolean; label?: string }>()
const emit = defineEmits<{ submit: [instruction: string] }>()
const { t } = useI18n()
const text = ref('')

function submit() {
  const v = text.value.trim()
  if (v.length >= 3) emit('submit', v)
}
defineExpose({ clear: () => (text.value = '') })
</script>

<template>
  <form class="flex items-start gap-2" @submit.prevent="submit">
    <UTextarea
      v-model="text" :rows="1" autoresize :maxrows="4" :maxlength="1000" class="min-w-0 flex-1"
      :placeholder="placeholder" :aria-label="label ?? t('revise.instruction')"
      @keydown.enter.exact.prevent="submit"
    />
    <UButton type="submit" variant="soft" icon="i-lucide-sparkles" :loading="busy" :disabled="text.trim().length < 3" :label="t('revise.propose')" />
  </form>
</template>
