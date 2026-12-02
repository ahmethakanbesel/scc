<script setup lang="ts">
import type { NavigationMenuItem } from '@nuxt/ui'
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api } from './api/client'
import type { Settings } from './api/client'
import { setLocale, setTimeZone, uiLocales, type Locale } from './i18n'
import { can, session } from './session'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()

const tenant = computed(() => route.params.tenant as string | undefined)
const items = computed<NavigationMenuItem[]>(() =>
  tenant.value
    ? [
        { label: t('nav.campaigns'), icon: 'i-lucide-megaphone', to: `/t/${tenant.value}/campaigns`, active: route.path.includes('/campaigns') },
        { label: t('nav.settings'), icon: 'i-lucide-sliders-horizontal', to: `/t/${tenant.value}/settings` },
        ...(can(tenant.value, 'admin') ? [{ label: t('nav.members'), icon: 'i-lucide-users', to: `/t/${tenant.value}/members` }] : []),
      ]
    : [],
)
const tenants = computed(() => (session.me?.memberships ?? []).map((m) => ({ label: m.tenant_name, value: m.tenant_slug })))
const role = computed(() => session.me?.memberships.find((m) => m.tenant_slug === tenant.value)?.role)

// Dates and times follow the brand's time zone.
watch([tenant, () => session.me?.id], ([slug, me]) => {
  if (slug && me) api.get<Settings>(`/t/${slug}/settings`).then((s) => setTimeZone(s.timezone), () => {})
}, { immediate: true })

function switchTenant(slug: string) {
  router.push(`/t/${slug}/campaigns`)
}
async function switchLocale(l: Locale) {
  setLocale(l)
  if (session.me) await api.patch('/me', { locale: l }).catch(() => undefined)
}
async function logout() {
  await api.post('/auth/logout').catch(() => undefined)
  session.me = null
  router.push('/login')
}
</script>

<template>
  <UApp :tooltip="{ delayDuration: 200 }" :locale="uiLocales[locale as Locale]">
    <RouterView v-if="!session.me || !tenant" />
    <UDashboardGroup v-else unit="rem" :persistent="false">
      <UDashboardSidebar
        :default-size="15" :min-size="15" :max-size="15" :resizable="false" :collapsible="false" class="scc-rail"
        :ui="{ root: 'border-e-0', content: 'scc-rail', header: 'h-16 px-4', body: 'px-3 gap-5', footer: 'px-3 py-3 border-t border-default flex-col items-stretch gap-2' }"
      >
        <template #header>
          <RouterLink :to="`/t/${tenant}/campaigns`" class="flex items-center gap-2.5 min-w-0 rounded-md focus-visible:outline-2">
            <img src="/favicon.svg" alt="" class="size-7 shrink-0 rounded-md ring-1 ring-white/10" />
            <span class="text-[13px] leading-4 font-bold text-white">{{ t('app.name_line1') }}<br />{{ t('app.name_line2') }}</span>
          </RouterLink>
        </template>

        <USelect
          :model-value="tenant" :items="tenants" :aria-label="t('nav.tenant')" icon="i-lucide-building-2" size="sm"
          @update:model-value="(v: any) => switchTenant(String(v))"
        />
        <UButton
          v-if="can(tenant, 'write')" icon="i-lucide-plus" :label="t('nav.new_campaign')" block :to="`/t/${tenant}/campaigns/new`"
          class="bg-scc-600 text-white hover:bg-scc-500 active:bg-scc-700 focus-visible:outline-scc-300"
        />
        <UNavigationMenu :items="items" orientation="vertical" :ui="{ link: 'py-2 px-2.5 text-[13px]', linkLeadingIcon: 'size-4' }" />

        <template #footer>
          <div class="flex items-center justify-between gap-2">
            <UUser
              :name="session.me.name" :description="role ? t(`role.${role}`) : ''"
              :avatar="{ text: session.me.name.split(' ').map((p) => p[0]).join('').slice(0, 2), class: 'bg-scc-200', ui: { fallback: 'text-scc-950 font-bold' } }"
              :ui="{ name: 'text-white text-[13px]', description: 'text-[12px]' }"
            />
            <UButton icon="i-lucide-log-out" variant="ghost" color="neutral" size="sm" :aria-label="t('nav.logout')" @click="logout" />
          </div>
          <div class="flex gap-1" role="group" :aria-label="t('nav.language')">
            <UButton
              v-for="l in (['tr', 'en'] as const)" :key="l" size="xs" :variant="locale === l ? 'solid' : 'ghost'" color="neutral"
              :label="l.toUpperCase()" :aria-pressed="locale === l" @click="switchLocale(l)"
            />
          </div>
        </template>
      </UDashboardSidebar>

      <RouterView :key="route.fullPath.split('?')[0]" />
    </UDashboardGroup>
  </UApp>
</template>
