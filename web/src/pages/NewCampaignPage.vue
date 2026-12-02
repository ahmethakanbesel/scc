<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, ApiError, idempotencyKey, type Campaign, type CheckFailure } from '../api/client'
import ProblemList from '../components/ProblemList.vue'

const { t, tm, rt } = useI18n()
const route = useRoute()
const router = useRouter()
const tenant = route.params.tenant as string
const brief = ref('')
const scenario = ref('')
const busy = ref(false)
const failure = ref<CheckFailure | null>(null)
const error = ref('')
const MIN_BRIEF = 10
const short = computed(() => brief.value.trim().length < MIN_BRIEF)
const examples = computed(() => (tm('new.examples') as unknown as string[]).map((e) => rt(e)))
const scenarios = ['', 'invalid_json', 'schema_error', 'refusal'].map((s) => ({ label: s ? t(`scenario.${s}`) : t('scenario.none'), value: s }))

async function submit() {
  busy.value = true
  failure.value = null
  error.value = ''
  try {
    const headers: Record<string, string> = { 'Idempotency-Key': idempotencyKey() }
    if (scenario.value) headers['X-Mock-Scenario'] = scenario.value
    const c = await api.post<Campaign>(`/t/${tenant}/campaigns`, { brief: brief.value }, headers)
    router.push(`/t/${tenant}/campaigns/${c.id}`)
  } catch (e) {
    if (e instanceof ApiError && e.status === 422) failure.value = e.body as CheckFailure
    else error.value = e instanceof ApiError ? `error.${e.code}` : 'error.internal'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <UDashboardPanel>
    <template #header>
      <UDashboardNavbar :title="t('new.title')" />
    </template>
    <template #body>
      <form class="max-w-3xl space-y-4" @submit.prevent="submit">
        <section class="rounded border border-default bg-default p-5">
          <h2 class="panel-title mb-3">{{ t('new.brief') }}</h2>
          <UTextarea v-model="brief" :rows="6" autoresize class="w-full" :placeholder="t('new.placeholder')" :aria-label="t('new.brief')" required />
          <p class="mt-2 text-[12px] text-muted">{{ t('new.hint') }}</p>
          <div class="mt-3 flex flex-wrap gap-2">
            <UButton
              v-for="(ex, i) in examples" :key="i" size="xs" variant="soft" color="neutral" class="max-w-full sm:max-w-80"
              :ui="{ label: 'truncate' }" :label="ex" :title="ex" :aria-label="t('new.use_example', { brief: ex })" @click="brief = ex"
            />
          </div>
        </section>
        <details class="rounded border border-default bg-default p-4 text-[13px]">
          <summary class="cursor-pointer text-muted">{{ t('new.advanced') }}</summary>
          <UFormField :label="t('new.scenario')" class="mt-3 max-w-xs">
            <USelect v-model="scenario" :items="scenarios" class="w-full" />
          </UFormField>
        </details>
        <div class="flex items-center gap-3">
          <UButton type="submit" icon="i-lucide-sparkles" :loading="busy" :disabled="short" :label="t('new.submit')" aria-describedby="brief-status" />
          <span id="brief-status" class="text-[13px] text-muted" aria-live="polite">{{ busy ? t('new.working') : short ? t('new.too_short', { n: MIN_BRIEF }) : '' }}</span>
        </div>
        <div v-if="failure" class="rounded border border-error/30 bg-error/5 p-4" role="alert">
          <p class="font-semibold text-error">{{ t(`error.${failure.code}`) }}</p>
          <p v-if="failure.attempts" class="mb-2 text-[13px] text-muted">{{ t('new.attempts', { n: failure.attempts }) }}</p>
          <ProblemList :problems="failure.problems" />
        </div>
        <p v-if="error" class="text-error" role="alert">{{ t(error) }}</p>
      </form>
    </template>
  </UDashboardPanel>
</template>
