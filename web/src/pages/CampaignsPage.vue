<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type CampaignSummary } from '../api/client'
import StatusBadge from '../components/StatusBadge.vue'
import { can } from '../session'

const { t, d, n, locale } = useI18n()
const route = useRoute()
const tenant = route.params.tenant as string
const campaigns = ref<CampaignSummary[] | null>(null)
const error = ref('')
const query = ref('')
const status = ref('all')
const statuses = computed(() => [
  { label: t('campaigns.all_statuses'), value: 'all' },
  ...(['draft', 'ready', 'approved', 'launched', 'cancelled'] as const).map((s) => ({ label: t(`status.${s}`), value: s })),
])
// Name search ignores case the way the UI language writes it (İ/i in Turkish).
const shown = computed(() => {
  const q = query.value.trim().toLocaleLowerCase(locale.value)
  return (campaigns.value ?? []).filter((c) => (status.value === 'all' || c.status === status.value) && (!q || (c.name || '').toLocaleLowerCase(locale.value).includes(q)))
})

onMounted(async () => {
  try {
    campaigns.value = (await api.get<{ campaigns: CampaignSummary[] }>(`/t/${tenant}/campaigns`)).campaigns
  } catch {
    error.value = 'error.internal'
  }
})
</script>

<template>
  <UDashboardPanel>
    <template #header>
      <UDashboardNavbar :title="t('campaigns.title')">
        <template #right>
          <UButton v-if="can(tenant, 'write')" icon="i-lucide-plus" :label="t('nav.new_campaign')" :to="`/t/${tenant}/campaigns/new`" />
        </template>
      </UDashboardNavbar>
    </template>
    <template #body>
      <p v-if="error" class="text-error" role="alert">{{ t(error) }}</p>
      <div v-else-if="campaigns === null" class="space-y-2">
        <USkeleton v-for="i in 4" :key="i" class="h-12 w-full" />
      </div>
      <div v-else-if="campaigns.length === 0" class="rounded border border-default bg-default p-10 text-center">
        <p class="font-semibold text-highlighted">{{ t('campaigns.empty_title') }}</p>
        <p class="mt-1 text-[13px] text-muted">{{ t('campaigns.empty_body') }}</p>
      </div>
      <div v-else class="overflow-hidden rounded border border-default bg-default">
        <div class="flex flex-wrap items-center gap-2 border-b border-default px-4 py-3">
          <UInput v-model="query" icon="i-lucide-search" size="sm" class="w-64" :placeholder="t('campaigns.search')" :aria-label="t('campaigns.search')" />
          <USelect v-model="status" :items="statuses" size="sm" class="w-44" :aria-label="t('campaigns.status')" />
          <span class="ms-auto text-[12px] text-muted" aria-live="polite">{{ t('campaigns.count', { shown: n(shown.length, 'integer'), total: n(campaigns.length, 'integer') }) }}</span>
        </div>
        <p v-if="!shown.length" class="px-4 py-6 text-center text-[13px] text-muted">{{ t('campaigns.no_match') }}</p>
        <table v-else class="w-full text-[13px]">
          <thead class="bg-muted text-start text-[11px] font-bold uppercase tracking-wider text-toned">
            <tr>
              <th class="px-4 py-2.5 text-start">{{ t('campaigns.name') }}</th>
              <th class="px-4 py-2.5 text-start">{{ t('campaigns.status') }}</th>
              <th class="px-4 py-2.5 text-start">{{ t('campaigns.channels') }}</th>
              <th class="px-4 py-2.5 text-start">{{ t('campaigns.created') }}</th>
              <th class="px-4 py-2.5 text-start">{{ t('campaigns.launched') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in shown" :key="c.id" class="border-t border-default hover:bg-muted">
              <td class="px-4 py-3">
                <RouterLink :to="c.status === 'launched' ? `/t/${tenant}/campaigns/${c.id}/live` : `/t/${tenant}/campaigns/${c.id}`" class="font-semibold text-highlighted hover:underline">
                  {{ c.name || t('campaigns.untitled') }}
                </RouterLink>
              </td>
              <td class="px-4 py-3"><StatusBadge kind="campaign" :value="c.status" size="sm" /></td>
              <td class="px-4 py-3">{{ c.channels.map((ch) => t(`channel.${ch}`)).join(', ') || '—' }}</td>
              <td class="num px-4 py-3">{{ d(new Date(c.created_at), 'short') }}</td>
              <td class="num px-4 py-3">{{ c.launched_at ? d(new Date(c.launched_at), 'short') : '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </UDashboardPanel>
</template>
