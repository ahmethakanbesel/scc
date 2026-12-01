<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, ApiError, type Me } from '../api/client'
import { setLocale } from '../i18n'
import { session } from '../session'

const { t } = useI18n()
const router = useRouter()
const route = useRoute()
const email = ref('admin@example.com')
const password = ref('')
const error = ref('')
const busy = ref(false)

async function submit() {
  busy.value = true
  error.value = ''
  try {
    session.me = await api.post<Me>('/auth/login', { email: email.value, password: password.value })
    setLocale(session.me.locale)
    const next = (route.query.next as string) || `/t/${session.me.memberships[0]?.tenant_slug}/campaigns`
    router.push(next)
  } catch (e) {
    error.value = e instanceof ApiError ? `error.${e.code}` : 'error.internal'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main class="grid min-h-dvh place-items-center bg-[var(--color-rail)] p-6">
    <form class="w-full max-w-sm space-y-5 rounded border border-default bg-default p-8" @submit.prevent="submit">
      <div class="flex items-center gap-2.5">
        <img src="/favicon.svg" alt="" class="size-8 rounded-md" />
        <h1 class="text-lg font-bold text-highlighted">{{ t('app.name') }}</h1>
      </div>
      <UFormField :label="t('login.email')" name="email">
        <UInput v-model="email" type="email" autocomplete="username" class="w-full" required />
      </UFormField>
      <UFormField :label="t('login.password')" name="password">
        <UInput v-model="password" type="password" autocomplete="current-password" class="w-full" required />
      </UFormField>
      <p v-if="error" class="text-[13px] text-error" role="alert">{{ t(error) }}</p>
      <UButton type="submit" block :loading="busy" :label="t('login.submit')" />
      <p class="text-[12px] leading-5 text-muted">{{ t('login.demo_hint') }}</p>
    </form>
  </main>
</template>
