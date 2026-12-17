import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'

// One local workspace. Never redirect to a login, public site or visitor area.
const routes: RouteRecordRaw[] = [
  { path: '/', name: 'AdminDashboard', component: () => import('@/views/admin/DashboardView.vue'), meta: { titleKey: 'nav.dashboard' } },
  { path: '/admin/accounts', name: 'AdminAccounts', component: () => import('@/views/admin/AccountsView.vue'), meta: { titleKey: 'nav.accounts' } },
  { path: '/admin/groups', name: 'AdminGroups', component: () => import('@/views/admin/GroupsView.vue'), meta: { titleKey: 'nav.groups' } },
  { path: '/keys', name: 'Keys', component: () => import('@/views/user/KeysView.vue'), meta: { titleKey: 'nav.apiKeys' } },
  { path: '/usage', name: 'Usage', component: () => import('@/views/user/UsageView.vue'), meta: { titleKey: 'nav.usage' } },
  { path: '/admin/usage', redirect: '/usage' },
  { path: '/admin/proxies', name: 'AdminProxies', component: () => import('@/views/admin/ProxiesView.vue'), meta: { titleKey: 'nav.proxies' } },
  { path: '/admin/channels', redirect: '/admin/channels/pricing' },
  { path: '/admin/channels/pricing', name: 'AdminChannels', component: () => import('@/views/admin/ChannelsView.vue'), meta: { titleKey: 'nav.channelPricing' } },
  { path: '/admin/channels/monitor', name: 'AdminChannelMonitor', component: () => import('@/views/admin/ChannelMonitorView.vue'), meta: { titleKey: 'nav.channelMonitor' } },
  { path: '/admin/ops', name: 'AdminOps', component: () => import('@/views/admin/ops/OpsDashboard.vue'), meta: { titleKey: 'nav.ops' } },
  { path: '/admin/settings', name: 'AdminSettings', component: () => import('@/views/admin/PersonalSettingsView.vue'), meta: { titleKey: 'nav.settings' } },
  { path: '/:pathMatch(.*)*', redirect: '/' }
]

export default createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior: () => ({ top: 0 })
})
