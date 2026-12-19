import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import PersonalSettingsView from '../PersonalSettingsView.vue'

const mocks = vi.hoisted(() => ({
  training: vi.fn(),
  saveTraining: vi.fn(),
  settings: vi.fn(),
  saveSettings: vi.fn(),
  saveAudio: vi.fn(),
  saved: { pause_on_degraded: true, auto_relogin_enabled: true }
}))

vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ locale: { value: 'zh' }, t: (key: string) => key }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/api/admin/accountAudio', () => ({
  accountAudio: {
    trainingSettings: mocks.training,
    saveTrainingSettings: mocks.saveTraining,
    automationSettings: mocks.settings,
    saveAutomationSettings: mocks.saveSettings,
    settings: vi.fn(async () => ({ enabled: false, interval_minutes: 2 })),
    save: mocks.saveAudio
  }
}))
vi.mock('@/api/workspace', () => ({
  workspaceAPI: {
    procurementSettings: vi.fn(async () => ({ interval_minutes: 10 })),
    proxy: vi.fn(async () => ({ host: '', port: 0 }))
  }
}))
vi.mock('@/api/admin/settings', () => ({
  getRateLimit429CooldownSettings: vi.fn(async () => ({ enabled: true, cooldown_seconds: 30 })),
  getOverloadCooldownSettings: vi.fn(async () => ({ enabled: true, cooldown_minutes: 1 })),
  updateRateLimit429CooldownSettings: vi.fn(),
  updateOverloadCooldownSettings: vi.fn()
}))

enableAutoUnmount(afterEach)

describe('Automatic account actions', () => {
  beforeEach(() => {
    localStorage.clear()
    mocks.training.mockReset().mockResolvedValue({ enabled: true, pending: 0, confirmed: 0, failed: 0 })
    mocks.saveTraining.mockReset().mockImplementation(async enabled => ({ enabled, pending: 4, confirmed: 2, failed: 0 }))
    mocks.saved.pause_on_degraded = true
    mocks.saved.auto_relogin_enabled = true
    mocks.settings.mockReset().mockImplementation(async () => ({ ...mocks.saved }))
    mocks.saveSettings.mockReset().mockImplementation(async (settings) => {
      Object.assign(mocks.saved, settings)
      return { ...mocks.saved }
    })
    mocks.saveAudio.mockReset().mockImplementation(async (enabled, interval_minutes) => ({ enabled, interval_minutes }))
  })

  it('saves a single training choice and distinguishes pending from confirmed accounts', async () => {
    const view = mount(PersonalSettingsView)
    await flushPromises()
    const control = view.get('[data-testid="training-enabled"]')
    expect((control.element as HTMLInputElement).checked).toBe(true)
    expect(view.text()).toContain('也许能有效减少降智率')
    expect(view.text()).toContain('需二验的账号须手动重新登录成功后才会同步')
    await control.setValue(false)
    await view.findAll('form')[2]!.trigger('submit')
    await flushPromises()
    expect(mocks.saveTraining).toHaveBeenCalledWith(false)
    expect(view.text()).toContain('待同步 4')
    expect(mocks.saveSettings).not.toHaveBeenCalled()
    expect(mocks.saveAudio).not.toHaveBeenCalled()
  })

  it('preserves a disabled setting on upgrade without submitting changes on load', async () => {
    mocks.training.mockResolvedValue({ enabled: false, pending: 0, confirmed: 5, failed: 1 })
    const view = mount(PersonalSettingsView)
    await flushPromises()
    expect((view.get('[data-testid="training-enabled"]').element as HTMLInputElement).checked).toBe(false)
    expect(view.text()).toContain('未确认 1')
    expect(mocks.saveTraining).not.toHaveBeenCalled()
  })

  it('persists independent switches without enabling automatic checks', async () => {
    const view = mount(PersonalSettingsView)
    await flushPromises()
    expect((view.get('[data-testid="pause-on-degraded"]').element as HTMLInputElement).checked).toBe(true)
    expect((view.get('[data-testid="auto-relogin-enabled"]').element as HTMLInputElement).checked).toBe(true)
    await view.get('[data-testid="pause-on-degraded"]').setValue(false)
    await view.get('[data-testid="auto-relogin-enabled"]').setValue(false)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.saveSettings).toHaveBeenLastCalledWith({ pause_on_degraded: true, auto_relogin_enabled: false })
    expect(mocks.saveAudio).not.toHaveBeenCalled()
    expect((view.get('[data-testid="pause-on-degraded"]').element as HTMLInputElement).checked).toBe(false)
    await view.findAll('form')[1]!.trigger('submit')
    await flushPromises()
    expect(mocks.saveSettings).toHaveBeenLastCalledWith({ pause_on_degraded: false, auto_relogin_enabled: false })
    expect(mocks.saveAudio).toHaveBeenLastCalledWith(false, 2)
    view.unmount()
    const reopened = mount(PersonalSettingsView)
    await flushPromises()
    expect((reopened.get('[data-testid="pause-on-degraded"]').element as HTMLInputElement).checked).toBe(false)
    expect((reopened.get('[data-testid="auto-relogin-enabled"]').element as HTMLInputElement).checked).toBe(false)
    expect((reopened.get('[data-testid="audio-enabled"]').element as HTMLInputElement).checked).toBe(false)
    await reopened.get('[data-testid="auto-relogin-enabled"]').setValue(true)
    await reopened.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.saveSettings).toHaveBeenLastCalledWith({ pause_on_degraded: false, auto_relogin_enabled: true })
  })
})
