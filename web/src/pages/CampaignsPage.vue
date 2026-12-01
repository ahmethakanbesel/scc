<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, type CampaignSummary } from '../api/client'
import StatusBadge from '../components/StatusBadge.vue'
import { can } from '../session'

const { t, d } = useI18n()
const route = useRoute()
const tenant = route.params.tenant as string
const campaigns = ref<CampaignSummary[] | null>(null)
const error = ref('')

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
        <table class="w-full text-[13px]">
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
            <tr v-for="c in campaigns" :key="c.id" class="border-t border-default hover:bg-muted">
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
