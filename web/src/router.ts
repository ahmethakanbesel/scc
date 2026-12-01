import { createRouter, createWebHistory } from 'vue-router'
import { firstTenant, loadMe, membership, session } from './session'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', name: 'login', component: () => import('./pages/LoginPage.vue'), meta: { public: true } },
    { path: '/t/:tenant/campaigns', name: 'campaigns', component: () => import('./pages/CampaignsPage.vue') },
    { path: '/t/:tenant/campaigns/new', name: 'new-campaign', component: () => import('./pages/NewCampaignPage.vue') },
    { path: '/t/:tenant/campaigns/:id', name: 'campaign', component: () => import('./pages/CampaignPage.vue') },
    { path: '/t/:tenant/campaigns/:id/live', name: 'live', component: () => import('./pages/LivePage.vue') },
    { path: '/t/:tenant/settings', name: 'settings', component: () => import('./pages/SettingsPage.vue') },
    { path: '/t/:tenant/members', name: 'members', component: () => import('./pages/MembersPage.vue') },
    { path: '/:pathMatch(.*)*', name: 'home', component: () => import('./pages/LoginPage.vue') },
  ],
})

router.beforeEach(async (to) => {
  if (!session.loaded) await loadMe()
  if (to.meta.public) return session.me && firstTenant.value ? { name: 'campaigns', params: { tenant: firstTenant.value } } : true
  if (!session.me) return { name: 'login', query: { next: to.fullPath } }
  const slug = to.params.tenant as string | undefined
  if (!slug || !membership(slug)) {
    return firstTenant.value ? { name: 'campaigns', params: { tenant: firstTenant.value } } : { name: 'login' }
  }
  return true
})
