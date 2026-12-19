import { describe, expect, it, vi } from 'vitest'
import router from '../index'

describe('personal workspace', () => {
  it('renders the dashboard directly at the root', () => {
    const home = router.resolve('/')
    expect(home.name).toBe('AdminDashboard')
    expect(home.meta.titleKey).toBe('nav.dashboard')
    expect(home.matched[0].redirect).toBeUndefined()
  })

  it.each(['/keys', '/admin/proxies', '/login', '/register', '/setup', '/profile', '/admin/users',
    '/admin/channels', '/admin/channels/pricing', '/admin/channels/monitor',
    '/admin/subscriptions', '/payment', '/redeem', '/affiliate', '/admin/dashboard'
  ])('sends obsolete route %s home', path => {
    const match = router.resolve(path).matched.at(-1)
    expect(match?.redirect).toBe('/')
  })

  it.each([
    ['/usage?view=analysis&merchant=8', '/degradation?merchant=8'],
    ['/usage?view=activity&job=42&trace=test', '/operations?job=42&trace=test']
  ])('preserves filters in old links for %s', async (from, target) => {
    const scroll = vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
    try {
      await router.push(from)
      expect(router.currentRoute.value.fullPath).toBe(target)
    } finally {
      scroll.mockRestore()
    }
  })

  it.each(['/usage', '/degradation', '/operations', '/admin/auto-login', '/admin/accounts', '/admin/settings'])(
    'retains %s without an authentication guard', path => {
      const match = router.resolve(path)
      expect(match.name).toBeTruthy()
      expect(match.meta.requiresAuth).toBeFalsy()
    }
  )
})
