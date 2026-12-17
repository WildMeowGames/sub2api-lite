import { createPinia } from 'pinia'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import AppSidebar from '../AppSidebar.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/' }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({
  sidebarCollapsed: false, mobileOpen: false, cachedPublicSettings: { channel_monitor_enabled: true }
}) }))

describe('personal navigation', () => {
  it('leads with home and only links to local tools', () => {
    const view = mount(AppSidebar, { global: {
      plugins: [createPinia()],
      stubs: { Icon: true, RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } }
    } })
    const links = view.findAll('nav a')
    expect(links.map(link => link.attributes('href'))).toEqual([
      '/', '/admin/accounts', '/admin/groups', '/keys', '/usage', '/admin/proxies',
      '/admin/channels/pricing', '/admin/channels/monitor', '/admin/ops', '/admin/settings'
    ])
    expect(links[0].text()).toContain('nav.dashboard')
    expect(links[0].classes()).toContain('sidebar-link-active')
  })
})
