<script setup lang="ts">
import { useToast } from '@nuxt/ui/composables'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError, type IngestKey, type NewIngestKey } from '../api/client'

const props = defineProps<{ tenant: string }>()
const { t, d } = useI18n()
const toast = useToast()
const keys = ref<IngestKey[]>([])
const name = ref('')
const created = ref<NewIngestKey | null>(null)

async function load() {
  keys.value = (await api.get<{ keys: IngestKey[] }>(`/t/${props.tenant}/ingest-keys`)).keys
}
async function create() {
  try {
    created.value = await api.post<NewIngestKey>(`/t/${props.tenant}/ingest-keys`, { name: name.value })
    name.value = ''
    await load()
  } catch (e) {
    toast.add({ title: t(`error.${e instanceof ApiError ? e.code : 'internal'}`), color: 'error' })
  }
}
async function revoke(id: string) {
  await api.delete(`/t/${props.tenant}/ingest-keys/${id}`).catch(() => undefined)
  await load()
}
onMounted(load)
</script>

<template>
  <section class="space-y-4 rounded border border-default bg-default p-5">
    <div>
      <h2 class="panel-title">{{ t('keys.title') }}</h2>
      <p class="mt-1 text-[13px] text-muted">{{ t('keys.help') }}</p>
    </div>
    <div v-if="created" class="rounded border border-warning/40 bg-warning/5 p-3 text-[13px]" role="status">
      <p class="font-semibold">{{ t('keys.copy_now') }}</p>
      <code class="mt-1 block break-all font-mono text-[12px]">{{ created.key }}</code>
    </div>
    <table v-if="keys.length" class="w-full text-[13px]">
      <thead class="text-[11px] font-bold uppercase tracking-wider text-toned">
        <tr><th class="py-1 text-start">{{ t('keys.name') }}</th><th class="py-1 text-start">{{ t('keys.id') }}</th><th class="py-1 text-start">{{ t('keys.last_used') }}</th><th /></tr>
      </thead>
      <tbody>
        <tr v-for="k in keys" :key="k.id" class="border-t border-default">
          <td class="py-2">{{ k.name }}</td>
          <td class="py-2 font-mono text-[12px]">{{ k.id }}</td>
          <td class="num py-2">{{ k.revoked_at ? t('keys.revoked') : k.last_used_at ? d(new Date(k.last_used_at), 'short') : t('keys.never') }}</td>
          <td class="py-2 text-end">
            <UButton v-if="!k.revoked_at" size="xs" variant="ghost" color="error" :label="t('keys.revoke')" @click="revoke(k.id)" />
          </td>
        </tr>
      </tbody>
    </table>
    <form class="flex gap-2" @submit.prevent="create">
      <UInput v-model="name" :placeholder="t('keys.name_placeholder')" :aria-label="t('keys.name')" class="flex-1" required />
      <UButton type="submit" icon="i-lucide-key-round" :label="t('keys.create')" :disabled="!name.trim()" />
    </form>
  </section>
</template>
