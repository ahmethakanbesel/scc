<script setup lang="ts">
import { useToast } from '@nuxt/ui/composables'
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { api, ApiError, type Member } from '../api/client'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { session } from '../session'

const { t } = useI18n()
const route = useRoute()
const tenant = route.params.tenant as string
const toast = useToast()
const members = ref<Member[] | null>(null)
const password = ref<{ email: string; password: string } | null>(null)
const form = reactive({ email: '', name: '', role: 'marketer' as Member['role'], channels: ['sms', 'email'] as Member['channels'] })
const roles = (['admin', 'marketer', 'viewer'] as const).map((r) => ({ label: t(`role.${r}`), value: r }))
const channelItems = (['sms', 'email'] as const).map((c) => ({ label: t(`channel.${c}`), value: c }))

function fail(e: unknown) {
  toast.add({ title: t(`error.${e instanceof ApiError ? e.code : 'internal'}`), color: 'error', icon: 'i-lucide-circle-x' })
}
async function load() {
  members.value = (await api.get<{ members: Member[] }>(`/t/${tenant}/members`)).members
}
async function add() {
  try {
    const res = await api.post<{ member: Member; password?: string }>(`/t/${tenant}/members`, { ...form })
    if (res.password) password.value = { email: res.member.email, password: res.password }
    form.email = ''
    form.name = ''
    await load()
  } catch (e) {
    fail(e)
  }
}
// A change to someone's access, or their removal, waits for a confirmation.
const pending = ref<{ kind: 'update' | 'remove'; member: Member; role: Member['role']; channels: Member['channels'] } | null>(null)
const pendingOpen = computed({ get: () => pending.value !== null, set: (v) => { if (!v) pending.value = null } })
const busy = ref(false)
function ask(kind: 'update' | 'remove', m: Member, change: Partial<Pick<Member, 'role' | 'channels'>> = {}) {
  pending.value = { kind, member: m, role: change.role ?? m.role, channels: change.channels ?? m.channels }
}
const accessText = (role: Member['role'], channels: Member['channels']) =>
  `${t(`role.${role}`)} · ${channels.map((c) => t(`channel.${c}`)).join(', ') || t('members.no_channels')}`
async function confirm() {
  const p = pending.value!
  busy.value = true
  try {
    if (p.kind === 'update') {
      await api.put(`/t/${tenant}/members/${p.member.user_id}`, { role: p.role, channels: p.channels })
      toast.add({ title: t('members.saved'), icon: 'i-lucide-check' })
    } else {
      await api.delete(`/t/${tenant}/members/${p.member.user_id}`)
    }
    pending.value = null
  } catch (e) {
    fail(e)
  } finally {
    busy.value = false
    await load().catch(fail)
  }
}
onMounted(() => load().catch(fail))
</script>

<template>
  <UDashboardPanel>
    <template #header>
      <UDashboardNavbar :title="t('members.title')" />
    </template>
    <template #body>
      <div class="max-w-4xl space-y-4">
        <div v-if="password" class="rounded border border-warning/40 bg-warning/5 p-3 text-[13px]" role="status">
          <p class="font-semibold">{{ t('members.password_once', { email: password.email }) }}</p>
          <code class="mt-1 block font-mono">{{ password.password }}</code>
        </div>
        <section class="overflow-hidden rounded border border-default bg-default">
          <USkeleton v-if="!members" class="m-4 h-24" />
          <table v-else class="w-full text-[13px]">
            <thead class="bg-muted text-[11px] font-bold uppercase tracking-wider text-toned">
              <tr>
                <th class="px-4 py-2 text-start">{{ t('members.person') }}</th>
                <th class="px-4 py-2 text-start">{{ t('members.role') }}</th>
                <th class="px-4 py-2 text-start">{{ t('members.channels') }}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              <tr v-for="m in members" :key="m.user_id" class="border-t border-default">
                <td class="px-4 py-2"><div class="font-semibold text-highlighted">{{ m.name }}</div><div class="text-muted">{{ m.email }}</div></td>
                <td class="px-4 py-2"><USelect :model-value="m.role" :items="roles" size="sm" class="w-36" :aria-label="t('members.role')" @update:model-value="(v: any) => ask('update', m, { role: v })" /></td>
                <td class="px-4 py-2"><USelect :model-value="m.channels" :items="channelItems" multiple size="sm" class="w-44" :aria-label="t('members.channels')" @update:model-value="(v: any) => ask('update', m, { channels: v })" /></td>
                <td class="px-4 py-2 text-end">
                  <UButton v-if="m.user_id !== session.me?.id" size="xs" variant="ghost" color="error" :label="t('members.remove')" @click="ask('remove', m)" />
                </td>
              </tr>
            </tbody>
          </table>
        </section>
        <ConfirmDialog
          v-if="pending" v-model:open="pendingOpen"
          :title="pending.kind === 'remove' ? t('members.remove_title', { name: pending.member.name }) : t('members.update_title', { name: pending.member.name })"
          :description="pending.kind === 'remove' ? t('members.remove_description') : t('members.update_description', { before: accessText(pending.member.role, pending.member.channels), after: accessText(pending.role, pending.channels) })"
          :confirm-label="pending.kind === 'remove' ? t('members.remove') : t('members.update')" :color="pending.kind === 'remove' ? 'error' : 'primary'"
          :busy="busy" @confirm="confirm"
        />
        <form class="space-y-3 rounded border border-default bg-default p-5" @submit.prevent="add">
          <h2 class="panel-title">{{ t('members.add') }}</h2>
          <div class="grid gap-3 sm:grid-cols-2">
            <UFormField :label="t('members.name')"><UInput v-model="form.name" class="w-full" required /></UFormField>
            <UFormField :label="t('login.email')"><UInput v-model="form.email" type="email" class="w-full" required /></UFormField>
            <UFormField :label="t('members.role')"><USelect v-model="form.role" :items="roles" class="w-full" /></UFormField>
            <UFormField :label="t('members.channels')"><USelect v-model="form.channels" :items="channelItems" multiple class="w-full" /></UFormField>
          </div>
          <UButton type="submit" icon="i-lucide-user-plus" :label="t('members.add')" />
        </form>
      </div>
    </template>
  </UDashboardPanel>
</template>
