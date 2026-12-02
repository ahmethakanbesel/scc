<script setup lang="ts">
import { useToast } from '@nuxt/ui/composables'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, ApiError, type Settings } from '../api/client'
import IngestKeys from '../components/IngestKeys.vue'
import { setTimeZone } from '../i18n'
import { can } from '../session'

const { t } = useI18n()
const route = useRoute()
const tenant = route.params.tenant as string
const toast = useToast()
const settings = ref<Settings | null>(null)
const busy = ref(false)
const admin = can(tenant, 'admin')
const languages = [{ label: 'Türkçe (TR)', value: 'tr' }, { label: 'English (EN)', value: 'en' }]
// IANA zones the browser knows; the API checks the value again.
const timezones = (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.('timeZone') ?? ['Europe/Istanbul', 'UTC']

onMounted(async () => {
  settings.value = await api.get<Settings>(`/t/${tenant}/settings`)
})

async function save() {
  busy.value = true
  try {
    const s = settings.value!
    settings.value = await api.put<Settings>(`/t/${tenant}/settings`, {
      ...s, quiet_hours_start: s.quiet_hours_start || null, quiet_hours_end: s.quiet_hours_end || null,
    })
    setTimeZone(settings.value.timezone)
    toast.add({ title: t('settings.saved'), icon: 'i-lucide-check' })
  } catch (e) {
    const code = e instanceof ApiError ? e.code : 'internal'
    const codes = (e instanceof ApiError && (e.params.codes as string[])) || []
    toast.add({ title: t(`error.${code}`), description: codes.map((c) => t(`settings_error.${c}`)).join(' '), color: 'error' })
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <UDashboardPanel>
    <template #header>
      <UDashboardNavbar :title="t('settings.title')" />
    </template>
    <template #body>
      <USkeleton v-if="!settings" class="h-48 w-full max-w-2xl" />
      <form v-else class="max-w-2xl space-y-4" @submit.prevent="save">
        <section class="space-y-4 rounded border border-default bg-default p-5">
          <h2 class="panel-title">{{ t('settings.content') }}</h2>
          <UFormField :label="t('settings.languages')" :help="t('settings.languages_help')">
            <USelect v-model="settings.enabled_languages" :items="languages" multiple class="w-full" :disabled="!admin" />
          </UFormField>
          <UFormField :label="t('settings.fallback')" :help="t('settings.fallback_help')">
            <USelect v-model="settings.fallback_language" :items="languages" class="w-full" :disabled="!admin" />
          </UFormField>
        </section>
        <section class="space-y-4 rounded border border-default bg-default p-5">
          <h2 class="panel-title">{{ t('settings.sending') }}</h2>
          <UFormField :label="t('settings.timezone')" :help="t('settings.timezone_help')">
            <USelectMenu v-model="settings.timezone" :items="timezones" class="w-full" :disabled="!admin" :search-input="{ placeholder: t('settings.timezone_search') }" />
          </UFormField>
          <div class="grid grid-cols-2 gap-4">
            <UFormField :label="t('settings.quiet_start')" :help="t('settings.quiet_help')">
              <UInput v-model="settings.quiet_hours_start as string" type="time" class="w-full" :disabled="!admin" />
            </UFormField>
            <UFormField :label="t('settings.quiet_end')">
              <UInput v-model="settings.quiet_hours_end as string" type="time" class="w-full" :disabled="!admin" />
            </UFormField>
          </div>
        </section>
        <UButton v-if="admin" type="submit" :loading="busy" :label="t('common.save')" />
        <p v-else class="text-[13px] text-muted">{{ t('settings.admins_only') }}</p>
      </form>
      <IngestKeys v-if="admin" :tenant="tenant" class="mt-4 max-w-2xl" />
    </template>
  </UDashboardPanel>
</template>
