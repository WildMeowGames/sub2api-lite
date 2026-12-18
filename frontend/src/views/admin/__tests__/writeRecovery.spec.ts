import { mount, flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { bookAPI } from '@/api/purchaseBook'
import { dismissWrite, pendingWrites, trackWrite, writePrefix } from '@/api/writeRecovery'
import WriteRecovery from '../WriteRecovery.vue'

const apiClient = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient }))
vi.mock('@/api/clientObservations', () => ({ observeRequestFailure: vi.fn() }))

describe('关页与丢失响应后的本地结果核对', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.resetAllMocks()
    localStorage.clear()
  })
  afterEach(() => {
    for (const item of pendingWrites()) dismissWrite(item.trace)
    vi.useRealTimers()
  })
  it('发送前只保存定位信息，响应丢失后查询已提交的原记录，不重复登记', async () => {
    const trace = crypto.randomUUID()
    apiClient.post.mockImplementation(async () => {
      const raw = localStorage.getItem(writePrefix + trace)!
      expect(JSON.parse(raw)).toMatchObject({ action: 'record_purchase', order: 5, trace })
      expect(raw).not.toMatch(/secret|transaction_no|amount/)
      expect(pendingWrites()).toHaveLength(0)
      throw { status: 0 }
    })
    apiClient.get.mockResolvedValue({ data: { committed: true, id: 5, order_id: 5 } })
    const wrapper = mount(WriteRecovery)
    await expect(bookAPI.save('record_purchase', { transaction_no: 'secret', order_id: 5, amount: 1890 }, trace))
      .rejects.toMatchObject({ status: 0 })
    await flushPromises()
    expect(wrapper.text()).toContain('本地已保存')
    expect(wrapper.text()).toContain('采购单 #5')
    expect(apiClient.get).toHaveBeenCalledWith('/procurement/results/' + trace, { params: { action: 'record_purchase', job: undefined } })
    await vi.advanceTimersByTimeAsync(60000)
    expect(apiClient.post).toHaveBeenCalledOnce()
    expect(apiClient.get).toHaveBeenCalledOnce()
    await wrapper.findAll('button').at(-1)!.trigger('click')
    expect(pendingWrites()).toEqual([])
    wrapper.unmount()
  })
  it('刷新时从本机定位库存任务，暂时没有证据不作失败判断，联网后再核对', async () => {
    const trace = crypto.randomUUID()
    localStorage.setItem(writePrefix + trace, JSON.stringify({ trace, at: new Date().toISOString(), job: 13, action: 'create_account' }))
    localStorage.setItem(writePrefix + 'broken', '{')
    apiClient.get.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ data: { committed: false } })
      .mockResolvedValue({ data: { committed: true, account_id: 42, order_id: 8, job_id: 13 } })
    const wrapper = mount(WriteRecovery)
    await flushPromises()
    expect(wrapper.text()).toContain('暂时无法连接')
    await vi.advanceTimersByTimeAsync(2100)
    expect(wrapper.text()).toContain('暂未查到')
    window.dispatchEvent(new Event('online'))
    await flushPromises()
    expect(wrapper.text()).toContain('账号 #42')
    expect(wrapper.text()).toContain('采购单 #8')
    expect(apiClient.post).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it.each([
    ['delete_purchase', '已移至已删除', '/admin/procurement?view=orders&deleted=1'],
    ['restore_purchase', '本地已保存', '/admin/procurement?view=orders&order=8'],
    ['purge_purchase', '已彻底删除', '']
  ])('断线后只查询 %s 的结果，不重新执行删除或恢复', async (action, text, href) => {
    const trace = crypto.randomUUID()
    localStorage.setItem(writePrefix + trace, JSON.stringify({ trace, at: new Date().toISOString(), order: 8, action }))
    apiClient.get.mockResolvedValue({ data: { committed: true, id: 8, order_id: 8 } })
    const wrapper = mount(WriteRecovery)
    await flushPromises()
    expect(wrapper.text()).toContain(text)
    const links = wrapper.findAll('a').map(link => link.attributes('href')).filter(url => url?.startsWith('/admin/procurement'))
    expect(links).toEqual(href ? [href] : [])
    expect(apiClient.post).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('成功及明确的校验错误不留待查记录，服务异常保留原编号', async () => {
    const run = (status: number) => trackWrite(crypto.randomUUID(), 'deliver', 1, undefined, async () => {
      if (status !== 200) throw { status }
      return 4
    })
    expect(await run(200)).toBe(4)
    await expect(run(400)).rejects.toMatchObject({ status: 400 })
    expect(pendingWrites()).toHaveLength(0)
    await expect(run(503)).rejects.toMatchObject({ status: 503 })
    expect(pendingWrites()).toHaveLength(1)
  })
})
