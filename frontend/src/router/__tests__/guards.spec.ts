import { describe, expect, it } from 'vitest'
import router from '../index'

describe('personal workspace', () => {
  it('renders the dashboard directly at the root', () => {
    const home = router.resolve('/')
    expect(home.name).toBe('AdminDashboard')
    expect(home.meta.titleKey).toBe('nav.dashboard')
    expect(home.matched[0].redirect).toBeUndefined()
  })

  it.each(['/login', '/register', '/setup', '/profile', '/admin/users',
    '/admin/channels', '/admin/channels/pricing', '/admin/channels/monitor',
    '/admin/subscriptions', '/payment', '/redeem', '/affiliate', '/admin/dashboard'
  ])('sends obsolete route %s home', path => {
    const match = router.resolve(path).matched.at(-1)
    expect(match?.redirect).toBe('/')
  })

  it.each(['/keys', '/usage', '/admin/accounts', '/admin/proxies', '/admin/settings'])(
    'retains %s without an authentication guard', path => {
      const match = router.resolve(path)
      expect(match.name).toBeTruthy()
      expect(match.meta.requiresAuth).toBeFalsy()
    }
  )
})
