<script setup lang="ts">
import type { EditorToolbarItem } from '@nuxt/ui'
import { useI18n } from 'vue-i18n'

// Rich-text editor for the email body. Only simple formatting is offered; the server cleans the HTML
// against the same allowed tags (internal/emailhtml).
const model = defineModel<string>({ required: true })
const { t } = useI18n()

const items: EditorToolbarItem[][] = [
  [
    { kind: 'mark', mark: 'bold', icon: 'i-lucide-bold', 'aria-label': t('editor.bold') },
    { kind: 'mark', mark: 'italic', icon: 'i-lucide-italic', 'aria-label': t('editor.italic') },
    { kind: 'mark', mark: 'underline', icon: 'i-lucide-underline', 'aria-label': t('editor.underline') },
  ],
  [
    { kind: 'bulletList', icon: 'i-lucide-list', 'aria-label': t('editor.bullets') },
    { kind: 'orderedList', icon: 'i-lucide-list-ordered', 'aria-label': t('editor.numbers') },
  ],
]
</script>

<template>
  <UEditor v-slot="{ editor }" v-model="model" content-type="html" class="min-h-32 w-full rounded border border-default" :ui="{ content: 'px-3 py-2 text-[13px]' }">
    <UEditorToolbar :editor="editor" :items="items" class="border-b border-default px-1" />
  </UEditor>
</template>
