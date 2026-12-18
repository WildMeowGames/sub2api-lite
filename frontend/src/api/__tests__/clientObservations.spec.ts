import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { flushObservations, observeRequestFailure } from '../clientObservations'

describe('离线操作诊断', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })
  it('服务不可用时只暂存诊断，重传使用同一事件编号，不再提交业务请求', async () => {
    vi.useFakeTimers()
    const storage: Record<string, string> = {}
    vi.stubGlobal('localStorage', {
      setItem: (key: string, value: string) => { storage[key] = value },
      getItem: (key: string) => storage[key],
      removeItem: (key: string) => { delete storage[key] },
      get unused() { return false }
    })
    const fetch = vi.fn().mockRejectedValueOnce(new Error('lost')).mockResolvedValue({
      ok: true, status: 200, json: async () => ({ code: 0 })
    })
    vi.stubGlobal('fetch', fetch)
    const request = { action: 'pay', order: 1, trace: crypto.randomUUID() }
    observeRequestFailure(request, { status: 0, code: 'ETIMEDOUT', message: 'private detail' })
    await flushPromises()
    const payload = Object.values(storage)[0]
    expect(JSON.parse(payload)).toMatchObject({ ...request, reason: 'browser_timeout' })
    expect(payload).not.toContain('private detail')
    expect(fetch.mock.calls[0][0]).toBe('/api/v1/activity/observations')
    Object.defineProperty(localStorage, Object.keys(storage)[0], { enumerable: true, configurable: true, value: payload })
    flushObservations()
    await flushPromises()
    expect(fetch.mock.calls[1][1].body).toEqual(payload)
    expect(Object.keys(storage)).toHaveLength(0)
    expect(fetch.mock.calls.map(x => x[0])).toEqual(['/api/v1/activity/observations','/api/v1/activity/observations'])
  })
  it('后端已给出错误时不伪造网络错误', () => {
    const fetch = vi.fn()
    vi.stubGlobal('fetch', fetch)
    observeRequestFailure({ trace: crypto.randomUUID(), action: 'pay' }, { status: 400 })
    expect(fetch).not.toHaveBeenCalled()
  })
})
