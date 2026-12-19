import { createPinia } from 'pinia'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import AppSidebar from '../AppSidebar.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/' }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({
  sidebarCollapsed: false, mobileOpen: false
}) }))

describe('personal navigation', () => {
  it('leads with home and only links to local tools', () => {
    const view = mount(AppSidebar, { global: {
      plugins: [createPinia()],
      stubs: { Icon: true, RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } }
    } })
    const links = view.findAll('nav a')
    expect(view.findAll('nav > a')).toHaveLength(9)
    expect(links.map(link => link.attributes('href'))).toEqual([
      '/', '/admin/accounts', '/admin/procurement', '/admin/auto-login', '/usage', '/degradation', '/operations',
      '/admin/ops', '/admin/settings'
    ])
    expect(links[0].text()).toContain('nav.dashboard')
    expect(links[0].classes()).toContain('sidebar-link-active')
  })
})
