<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Piece } from '../api/client'
import BodyEditor from './BodyEditor.vue'
import Placeholdered from './Placeholdered.vue'
import ProblemList from './ProblemList.vue'
import StatusBadge from './StatusBadge.vue'

// received shows the piece as a customer gets it (the API's example); streaming holds the fields the
// AI has written so far while the piece is being generated.
const props = defineProps<{ piece: Piece; editable: boolean; received?: boolean; streaming?: Record<string, string> }>()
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
const shown = computed(() => (props.received && props.piece.example ? props.piece.example : props.piece.fields))
// The field the caret follows: the last one the stream has started.
const streamingField = computed(() => (props.streaming ? order.value.filter((f) => props.streaming![f] !== undefined).at(-1) : undefined))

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
        <StatusBadge kind="piece" :value="streaming ? 'generating' : piece.status" size="sm" />
      </span>
    </header>

    <div v-if="streaming" class="space-y-2 p-3 text-[13px]">
      <div v-for="f in order" v-show="streaming[f] !== undefined" :key="f">
        <span class="text-[11px] font-bold uppercase tracking-wider text-muted">{{ t(`field_name.${f}`) }}</span>
        <p class="whitespace-pre-line text-toned" :class="piece.channel === 'sms' ? 'font-mono text-[12px]' : ''">{{ streaming[f] }}<span v-if="f === streamingField" class="caret" /></p>
      </div>
      <p v-if="!streamingField" class="text-muted">{{ t('piece.writing') }}<span class="caret" /></p>
    </div>

    <div v-else-if="!editing" class="space-y-2 p-3 text-[13px]">
      <p v-if="!Object.keys(piece.fields).length" class="text-muted">{{ t('piece.empty') }}</p>
      <div v-for="f in order" v-show="shown[f]" :key="f">
        <div class="flex items-baseline justify-between gap-2">
          <span class="text-[11px] font-bold uppercase tracking-wider text-muted">{{ t(`field_name.${f}`) }}</span>
          <span
            v-if="piece.lengths[f]" class="num text-[11px]"
            :class="piece.lengths[f].length > piece.lengths[f].limit ? 'font-bold text-error' : 'text-muted'"
          >{{ n(piece.lengths[f].length, 'integer') }} / {{ n(piece.lengths[f].limit, 'integer') }}<span class="sr-only"> {{ t('piece.length_hint') }}</span></span>
        </div>
        <!-- The body's HTML was cleaned on the server against the allowed tags; example values are escaped. -->
        <div v-if="f === 'body' && isHTML(shown[f] ?? '')" class="prose-sm [&_li]:ms-4 [&_ol]:list-decimal [&_ul]:list-disc" v-html="shown[f]" />
        <p v-else-if="received && piece.example" class="whitespace-pre-line" :class="piece.channel === 'sms' ? 'font-mono text-[12px]' : ''">{{ shown[f] }}</p>
        <Placeholdered v-else :text="shown[f] ?? ''" />
        <p v-if="piece.channel === 'sms' && piece.lengths[f]" class="mt-1 text-[11px] text-muted">{{ t('piece.sms_budget', { limit: n(piece.lengths[f].limit, 'integer') }) }}</p>
      </div>
      <ProblemList :problems="piece.problems" />
      <UButton v-if="editable && Object.keys(piece.fields).length" size="xs" variant="ghost" icon="i-lucide-pencil" :label="t('piece.edit')" @click="edit" />
    </div>

    <form v-else class="space-y-3 p-3" @submit.prevent="save">
      <UFormField v-for="f in order" :key="f" :label="t(`field_name.${f}`)" :hint="piece.lengths[f] ? t('piece.limit', { limit: n(piece.lengths[f].limit, 'integer') }) : undefined">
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
