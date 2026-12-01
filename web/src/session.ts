import { computed, reactive } from 'vue'
import { api, type Me, type Membership } from './api/client'
import { setLocale } from './i18n'

export const session = reactive<{ me: Me | null; loaded: boolean }>({ me: null, loaded: false })

export async function loadMe() {
  try {
    session.me = await api.get<Me>('/me')
    setLocale(session.me.locale)
  } catch {
    session.me = null
  }
  session.loaded = true
}

export function membership(slug: string): Membership | undefined {
  return session.me?.memberships.find((m) => m.tenant_slug === slug)
}

export const firstTenant = computed(() => session.me?.memberships[0]?.tenant_slug)

export function can(slug: string, action: 'write' | 'launch' | 'admin'): boolean {
  const role = membership(slug)?.role
  if (action === 'admin') return role === 'admin'
  return role === 'admin' || role === 'marketer'
}
