<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Piece } from '../api/client'
import BodyEditor from './BodyEditor.vue'
import Placeholdered from './Placeholdered.vue'
import ProblemList from './ProblemList.vue'
import StatusBadge from './StatusBadge.vue'

const props = defineProps<{ piece: Piece; editable: boolean }>()
const emit = defineEmits<{ save: [fields: Record<string, string>] }>()
const { t, n } = useI18n()

const order = computed(() => (props.piece.channel === 'sms' ? ['text'] : ['subject', 'preview', 'headline', 'body', 'button']))
const editing = ref(false)
const draft = ref<Record<string, string>>({})

// A plain-text body becomes paragraphs when it is first edited in the rich-text editor.
function toHTML(text: string) {
  if (/<[a-z][\s\S]*>/i.test(text)) return text
  const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
  return text.split(/\n{2,}/).map((p) => `<p>${esc(p).replace(/\n/g, '<br>')}</p>`).join('')
}
const isHTML = (s: string) => /<[a-z][\s\S]*>/i.test(s)

function edit() {
  draft.value = Object.fromEntries(order.value.map((f) => [f, f === 'body' ? toHTML(props.piece.fields[f] ?? '') : (props.piece.fields[f] ?? '')]))
  editing.value = true
}
function save() {
  emit('save', { ...draft.value })
  editing.value = false
}
</script>

<template>
  <article class="rounded border border-default" :class="piece.status === 'invalid' || piece.status === 'failed' ? 'border-error/40' : ''">
    <header class="flex items-center justify-between gap-2 border-b border-default px-3 py-2">
      <span class="flex items-center gap-1.5 text-[12px] font-bold uppercase tracking-wider text-toned">
        <UIcon :name="piece.channel === 'sms' ? 'i-lucide-message-square' : 'i-lucide-mail'" class="size-3.5" />
        {{ t(`channel.${piece.channel}`) }}
      </span>
      <span class="flex items-center gap-1.5">
        <UBadge v-if="piece.source === 'manual'" :label="t('piece.edited')" variant="outline" color="neutral" size="sm" />
        <StatusBadge kind="piece" :value="piece.status" size="sm" />
      </span>
    </header>

    <div v-if="!editing" class="space-y-2 p-3 text-[13px]">
      <p v-if="!Object.keys(piece.fields).length" class="text-muted">{{ t('piece.empty') }}</p>
      <div v-for="f in order" v-show="piece.fields[f]" :key="f">
        <div class="flex items-baseline justify-between gap-2">
          <span class="text-[11px] font-bold uppercase tracking-wider text-muted">{{ t(`field_name.${f}`) }}</span>
          <span
            v-if="piece.lengths[f]" class="num text-[11px]"
            :class="piece.lengths[f].length > piece.lengths[f].limit ? 'font-bold text-error' : 'text-muted'"
            :title="t('piece.length_hint')"
          >{{ n(piece.lengths[f].length, 'integer') }} / {{ n(piece.lengths[f].limit, 'integer') }}</span>
        </div>
        <!-- The body's HTML was cleaned on the server against the allowed tags. -->
        <div v-if="f === 'body' && isHTML(piece.fields[f] ?? '')" class="prose-sm [&_li]:ms-4 [&_ol]:list-decimal [&_ul]:list-disc" v-html="piece.fields[f]" />
        <Placeholdered v-else :text="piece.fields[f] ?? ''" />
      </div>
      <ProblemList :problems="piece.problems" />
      <UButton v-if="editable && Object.keys(piece.fields).length" size="xs" variant="ghost" icon="i-lucide-pencil" :label="t('piece.edit')" @click="edit" />
    </div>

    <form v-else class="space-y-3 p-3" @submit.prevent="save">
      <UFormField v-for="f in order" :key="f" :label="t(`field_name.${f}`)">
        <BodyEditor v-if="f === 'body'" v-model="draft[f]!" />
        <UTextarea v-else v-model="draft[f]" :rows="2" autoresize class="w-full" />
      </UFormField>
      <p class="text-[12px] text-muted">{{ t('piece.placeholder_hint') }}</p>
      <div class="flex gap-2">
        <UButton type="submit" size="sm" :label="t('common.save')" />
        <UButton size="sm" variant="ghost" color="neutral" :label="t('common.cancel')" @click="editing = false" />
      </div>
    </form>
  </article>
</template>
