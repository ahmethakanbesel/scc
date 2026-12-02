<script setup lang="ts">
import { useI18n } from 'vue-i18n'

// Asks before an action that sends, removes or can't be undone. The default slot explains what happens.
const open = defineModel<boolean>('open', { required: true })
defineProps<{ title: string; description?: string; confirmLabel: string; color?: 'primary' | 'error'; icon?: string; busy?: boolean }>()
const emit = defineEmits<{ confirm: [] }>()
const { t } = useI18n()
</script>

<template>
  <UModal v-model:open="open" :title="title" :description="description" :ui="{ footer: 'justify-end' }">
    <template v-if="$slots.default" #body><slot /></template>
    <template #footer>
      <UButton variant="ghost" color="neutral" :label="t('common.back')" @click="open = false" />
      <UButton :color="color ?? 'primary'" :icon="icon" :loading="busy" :label="confirmLabel" data-test="confirm" @click="emit('confirm')" />
    </template>
  </UModal>
</template>
