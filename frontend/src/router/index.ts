import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'

// One local workspace. Never redirect to a login, public site or visitor area.
const routes: RouteRecordRaw[] = [
  { path: '/', name: 'AdminDashboard', component: () => import('@/views/admin/DashboardView.vue'), meta: { titleKey: 'nav.dashboard' } },
  { path: '/admin/accounts', name: 'AdminAccounts', component: () => import('@/views/admin/AccountsView.vue'), meta: { titleKey: 'nav.accounts' } },
  { path: '/admin/procurement', name: 'Procurement', component: () => import('@/views/admin/ProcurementView.vue'), meta: { titleKey: 'nav.procurement' } },
  { path: '/admin/auto-login', name: 'AutoLogin', component: () => import('@/views/admin/AutoLoginView.vue'), meta: { titleKey: 'nav.autoLogin' } },
  { path: '/usage', name: 'Usage', component: () => import('@/views/user/UsageView.vue'), meta: { titleKey: 'nav.usage' } },
  { path: '/degradation', name: 'DegradationAnalysis', component: () => import('@/views/user/DegradationAnalysis.vue'), meta: { titleKey: 'nav.degradation' } },
  { path: '/operations', name: 'OperationLog', component: () => import('@/views/user/OperationLog.vue'), meta: { titleKey: 'nav.operationLog' } },
  { path: '/admin/usage', redirect: '/usage' },
  { path: '/admin/ops', name: 'AdminOps', component: () => import('@/views/admin/ops/OpsDashboard.vue'), meta: { titleKey: 'nav.ops' } },
  { path: '/admin/settings', name: 'AdminSettings', component: () => import('@/views/admin/PersonalSettingsView.vue'), meta: { titleKey: 'nav.settings' } },
  { path: '/:pathMatch(.*)*', redirect: '/' }
]

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior: () => ({ top: 0 })
})

// Keep bookmarks and saved links from previous releases working.
router.beforeEach(to => {
  if (to.name !== 'Usage') return
  const { view, ...query } = to.query
  if (view === 'analysis' || view === 'activity') {
    return { name: view === 'analysis' ? 'DegradationAnalysis' : 'OperationLog', query, hash: to.hash, replace: true }
  }
})

export default router
