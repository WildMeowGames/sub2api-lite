import { describe, expect, it } from 'vitest'
import type { Job, Owner, Stock } from '@/api/purchaseBook'
import { inventoryCanLogin, inventoryStatus } from '../inventory'

const stock = { id: 1, product: 'account', state: 'used', account_id: 7 } as Stock
const owner = { id: 7, status: 'error' } as Owner
const job = { status: 'failed', reason: 'network' } as Job

describe('自动登录选择与归类', () => {
  it('待登录和失败任务统一使用登录入口', () => {
    expect(inventoryCanLogin({ ...stock, state: 'ready', account_id: null })).toBe(true)
    expect(inventoryCanLogin({ ...stock, state: 'reserved', account_id: null }, undefined, { ...job, status: 'paused' })).toBe(true)
    expect(inventoryCanLogin(stock, owner, job)).toBe(true)
    expect(inventoryStatus(stock, { ...job, status: 'paused' })).toBe('waiting')
    expect(inventoryStatus(stock, { ...job, status: 'waiting', unit_id: 0 })).toBe('waiting')
  })
  it('跳过已登录、正在处理和明确封禁或二验的账号', () => {
    expect(inventoryCanLogin(stock, { ...owner, status: 'active' }, job)).toBe(false)
    for (const reason of ['account_deleted', 'account_deactivated', 'phone_verification_required', 'email_verification_required']) {
      expect(inventoryCanLogin(stock, owner, { ...job, reason })).toBe(false)
    }
    for (const status of ['login', 'checking', 'renew', 'verify']) {
      expect(inventoryCanLogin(stock, owner, { ...job, status })).toBe(false)
    }
    expect(inventoryCanLogin(stock, { ...owner, upstream_at: '2026-12-19T00:00:00Z' }, job)).toBe(false)
    expect(inventoryCanLogin({ ...stock, void_at: '2026-12-19T00:00:00Z' }, owner, job)).toBe(false)
    expect(inventoryCanLogin({ ...stock, product: 'phone' }, owner, job)).toBe(false)
  })
  it('401、403、网络和普通 2FA 错误均保留失败原因', () => {
    for (const reason of ['401', 'login_forbidden', 'network', 'totp_rejected', 'security_check']) {
      expect(inventoryStatus(stock, { ...job, reason })).toBe('failed')
      expect(inventoryCanLogin(stock, owner, { ...job, reason })).toBe(true)
    }
    expect(inventoryStatus(stock, { ...job, reason: 'account_deactivated' })).toBe('banned')
    expect(inventoryStatus(stock, { ...job, reason: 'email_verification_required' })).toBe('verification')
    expect(inventoryStatus(stock, { ...job, status: 'done', reason: 'account_deactivated' })).toBe('linked')
  })
})
