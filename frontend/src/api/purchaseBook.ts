import { apiClient } from './client'
import { observeRequestFailure } from './clientObservations'
import { trackWrite } from './writeRecovery'
import type { ProcurementOffer, ProcurementProduct } from './workspace'

export type Product = 'account' | 'phone' | 'fee'
export interface Order {
  id: number
  merchant_id: number
  platform: string
  external_id: string
  product: Product
  shop: string
  title: string
  url: string
  currency: string
  quantity: number
  delivered: number
  cancelled_delivery?: number
  delivery_revision?: number
  used: number
  unit_price: number | null
  method: string
  status: string
  merchant_order: string
  paid_at: string
  created_at: string
  payment_id: number
  paid: number | null
  refunded: number
  net: number | null
}
export interface Stock {
  id: number
  order_id: number
  ordinal: number
  product: Product
  shop: string
  merchant_id: number
  label: string
  account_id: number | null
  state: string
  void_at: string
  paid_at: string
  delivered_at: string
  expires_at: string
  validity_hours: number
  used_at: string
  currency: string
  cost: number
  replacement_for: number | null
}
export interface Cash {
  issued_at?: string | null
  payment_fee?: number | null
  id: number
  order_id: number
  merchant_order: string
  transaction_no: string
  method: string
  currency: string
  amount: number
  refund_of: number | null
  refund_hold_id?: number | null
  refund_review_id?: number | null
  payer: string
  payee: string
  operator_name: string
  project: string
  shop: string
  occurred_at: string
  voucher: string
  files: number[]
  claim_id: number | null
  settled_at: string
}
export interface Job {
  id: number
  unit_id: number
  account_id: number
  proposed_name: string
  status: string
  reason: string
  updated_at: string
}
export interface Receipt {
  page_amount?: number | null
  payment_fee?: number | null
  id: number
  order_id: number
  merchant_order: string
  transaction_no: string | null
  payment_state: 'unknown' | 'pending' | 'paid' | 'closed' | 'refunded'
  method: string | null
  amount: number | null
  currency: string
  quantity: number | null
  delivered: number | null
  paid_at: string | null
  recorded_at: string
}
export interface DeliveryCheck {
  receipt_id: number
  order_id: number
  target: number
  state: 'waiting' | 'applied' | 'superseded' | 'withdrawn'
  revision: number
  added: number
  confirmed_at: string
  resolved_at: string | null
}
export const phoneDelivery = {
  unknown: '尚未确认', received: '已收到', missing: '未收到', expired: '已失效'
}
export const phoneReason = {
  manual_review: '人工核对', no_delivery: '未收到交付', timeout: '等待超时', network: '网络中断',
  rejected: '服务方拒绝', expired: '超过有效期', unexpected: '其他异常'
}
export interface PhoneReview {
  id: number
  hold_id: number
  billing: 'uncertain' | 'used' | 'released'
  delivery: keyof typeof phoneDelivery
  reason: keyof typeof phoneReason
  service_ref: string | null
  occurred_at: string
  recorded_at: string
}
export interface Hold {
  id: number
  job_id: number
  unit_id: number
  state: 'reserved' | 'uncertain' | 'used' | 'released'
  reserved_at: string
  resolved_at: string | null
}
export interface Owner {
  id: number
  name: string
  email: string
  status: string
  removed_at: string
  upstream_at: string
  ever_degraded: boolean
  created_at: string
}
export interface StoredQuote {
  trace_id: string
  recorded_at?: string
  store_price?: number | null
  quantity: number
  method: string
  total?: number | null
  fee?: number | null
  buyer_fee?: boolean | null
  subtotal?: number | null
}
export interface CheckoutReview {
  checkout_id: number
  method: string
  quantity: number
  lookup_trace: string | null
  checked_at: string | null
  total: number | null
  minimum: number | null
  maximum: number | null
  fee: number | null
  buyer_fee: boolean | null
  changed: boolean
}
export interface CheckoutAttempt {
  id: number
  order_id: number
  state: 'unconfirmed' | 'not_ordered' | 'identified' | 'paid'
  started_at: string
  resolved_at: string | null
}
export type CashierState = 'browser' | 'submitting' | 'unknown' | 'pending' | 'syncing' | 'manual' | 'received' | 'paid' | 'closed' | 'refunded'
export type PaymentMethod = 'wechat' | 'alipay'
export type CashierResult =
  | { state: 'ready'; id: number; url: string; total: number }
  | { state: 'existing' | 'unknown' | 'rejected'; id: number }
  | { state: 'price'; total: number }
  | { state: 'quantity'; minimum: number; maximum: number | null }
  | { state: 'method'; methods?: PaymentMethod[] }
  | { state: 'input'; message: string; profile: boolean }
  | { state: 'browser'; id: number }

export interface Books {
  cashiers?: Record<number, boolean>
  cashier_states?: Record<number, CashierState>
  source_history?: Record<number, { degraded_at?: string; removed_at?: string; upstream_at?: string }>
  phone_attribution?: Record<number, {
    target_unit: number | null
    charged_at: string
    reason: 'task' | 'time' | 'no_owner' | 'no_source' | 'currency'
  }>
  purchase_sets?: Record<number, number>
  checkouts?: Record<number, CheckoutAttempt>
  checkout_reviews?: Record<number, CheckoutReview>
  quotes?: Record<number, StoredQuote>
  receipts: Receipt[]
  delivery_checks?: Record<number, DeliveryCheck>
  checkout_changes: Record<number, { quoted_quantity: number; preferred_method: string }>
  holds: Hold[]
  phone_reviews?: PhoneReview[]
  week: Record<number, string>
  week_details?: Record<number, { as_of: string; event_id?: number; observed_at?: string; kind?: string; result?: string }>
  orders: Order[]
  stock: Stock[]
  cash: Cash[]
  jobs: Job[]
  accounts: Owner[]
  allocations: { payment_id: number; target_order: number; amount: number }[]
}
export interface Quote {
  offer: ProcurementOffer
  product: ProcurementProduct
  offset: number
  quantity: number
}
export interface Edit {
  action: string
  withOrder?: Order
  order?: Order
  stock?: Stock
  cash?: Cash
  job?: Job
  hold?: Hold
  owner?: Owner
  quote?: Quote
  ids?: number[]
}
export const names: Record<string, string> = {
  account: '账号',
  phone: '接码权益',
  fee: '共用费用',
  wechat: '微信',
  alipay: '支付宝',
  other: '其他',
  personal: '个人垫付',
  company: '公司支付',
  pending: '待付款',
  review: '待核对',
  receipt: '保存回执',
  hold_phone: '预留接码权益',
  release_phone: '确认未扣费并释放',
  uncertain_phone: '标记扣费待核对',
  spent_phone: '确认已消耗',
  review_phone: '补记交付结果',
  phone_pending: '已扣费待交付核对',
  uncertain: '扣费待核对',
  released: '已释放',
  cancelled: '已取消',
  paid: '待交付',
  partial: '部分交付',
  delivered: '已交付',
  delivery_closed: '交付已结清',
  review_delivery: '核对未发货退款',
  returned: '未发货已退',
  refunded: '已退款',
  ready: '可用',
  used: '已使用',
  reserved: '已预留',
  expired: '已过期',
  void: '已作废',
  waiting: '待本人授权',
  done: '已完成',
  skipped: '已跳过',
  paused: '已暂停',
  failed: '失败',
  renew: '待续期',
  checking: '复查中',
  verify: '待复查',
  verified: '已核实',
  removed: '本地移除',
  order: '登记采购',
  checkout: '前往商家结算',
  reset_checkout: '确认未下单',
  pay: '核对付款',
  refund: '登记退款',
  deliver: '确认交付',
  reserve: '发起授权',
  bind: '关联本人账号',
  rebind: '更正归属',
  unbind: '解除错误归属',
  correct: '更正实付金额',
  consume: '登记实际消耗',
  allocate: '分摊共用费用',
  replace: '登记免费补发',
  cancel: '取消本地订单',
  voucher: '登记凭证',
  claim: '生成报销单',
  settle: '确认到账',
  upstream_removed: '确认上游已删除',
  pause: '暂停',
  skip: '跳过并释放',
  resume: '继续',
  retry: '重试',
  no_data: '上游未返回额度', busy: '已有续期任务正在处理', tls: '证书校验失败',
  proxy: '代理异常', dns: '域名解析失败', timeout: '连接超时', interrupted: '处理已中断',
  throttled: '请求受限', transport: '网络连接中断', upstream: '上游异常', forbidden: '上游拒绝访问',
  changed: '账号或凭据已变化',
  network: '网络或代理异常',
  authorization: '需要本人授权',
  identity: '身份不匹配',
  unconfirmed: '需要核对结果'
}
export const money = (v: number | null | undefined, currency: string) =>
  v == null ? '未记录' : (currency === 'CNY' ? '¥' : currency + ' ') + (v / 100).toFixed(2)
export const dateTime = (s?: string | null) => (s ? new Date(s).toLocaleString('sv-SE').slice(0, 16) : '—')
export const bookAPI = {
  async purchase(quote: Quote, method: PaymentMethod, request: string, limit: number, linked?: { with_order: number; expected_members: number }) {
    const { offer, quantity, product, offset } = quote
    const data = {
      request, method, quantity, offset, ...linked, url: offer.url,
      product: product === 'chatgpt-plus' ? 'account' : 'phone',
      offer_id: offer.id, source_id: offer.sourceId, unit_price: Math.round((offer.price ?? 0) * 100),
      max_total: limit, visitor: offer.url.startsWith('https://www.16688.') ? crypto.randomUUID() : undefined
    }
    return (await apiClient.post<CashierResult>('/procurement/cashier', data, { timeout: 150000 })).data
  },
  async resumePayment(id: number) {
    return (await apiClient.post<{ id: number; url: string }>('/procurement/cashier/' + id, {})).data
  },
  async paymentResult(id: number) {
    return (await apiClient.post<{ state: CashierState }>('/procurement/cashier/' + id + '/result', {}, { timeout: 75000 })).data.state
  },
  async read() {
    return (await apiClient.get<Books>('/procurement/books')).data
  },
  async save(action: string, data: Record<string, unknown>, request = crypto.randomUUID()) {
    const started = performance.now()
    try {
      return await trackWrite(request, action, data.order_id, data.job_id, async () => {
        const saved = await apiClient.post<{ id: number }>('/procurement/actions/' + action, { data, request })
        return saved.data.id
      })
    } catch (error) {
      const id = (value: unknown) => typeof value === 'number' && Number.isSafeInteger(value) && value > 0 ? value : undefined
      observeRequestFailure({
        trace: request, action, order: id(data.order_id), job: id(data.job_id),
        account: id(data.account_id), hold: id(data.hold_id),
        duration_ms: Math.round(performance.now() - started)
      }, error)
      throw error
    }
  },
  async upload(id: number, file: File) {
    await apiClient.post('/procurement/vouchers/' + id, file, { headers: { 'Content-Type': file.type } })
  },
  async pack(ids: number[]) {
    return (
      await apiClient.post<Blob>(
        '/procurement/voucher-pack',
        { ids },
        { responseType: 'blob', timeout: 120000 }
      )
    ).data
  }
}
export function paymentFee(value: string, amount?: number) {
  const fee = value.trim()
  if (!fee) return undefined
  if (!/^\d{1,10}(?:\.\d{1,6})?$/.test(fee)) throw new Error('手续费最多支持六位小数')
  if (amount != null && Number(fee) > amount / 100) throw new Error('手续费不能超过实付金额')
  return fee
}
export function minor(v: string | number) {
  const text = String(v).trim()
  if (!/^\d{1,10}(?:\.\d{1,2})?$/.test(text)) throw new Error('请输入最多两位小数的金额')
  const [whole, fraction = ''] = text.split('.')
  return Number(whole) * 100 + Number(fraction.padEnd(2, '0'))
}
export function download(file: Blob, name: string) {
  const link = document.createElement('a')
  link.download = name
  link.href = URL.createObjectURL(file)
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 10000)
}
export function csvCell(value: unknown) {
  const s = String(value ?? '')
  const numeric = typeof value === 'number' && Number.isFinite(value)
  return '"' + ((!numeric && /^[\s]*[=+@-]/.test(s)) || /^\d{12,}$/.test(s) ? "'" : '') + s.replace(/"/g, '""') + '"'
}
export function cashNet(rows: Cash[]) {
  return rows.reduce((n, c) => n + (c.refund_of ? -c.amount : c.amount), 0)
}
export function claimAction(rows: Cash[]) {
  const total = cashNet(rows)
  return total > 0 ? '确认到账' : total < 0 ? '确认已冲减' : '确认已核销'
}
export function expenseState(c: Cash) {
  if (c.payer === 'company') return '公司支付'
  if (c.settled_at) return c.refund_of ? '已冲减' : '已报销'
  if (c.claim_id) return '已列单'
  if (!c.voucher?.trim() && !c.files.length) return '待补凭证'
  return c.refund_of ? '待冲减' : '待报销'
}
export function cashCSV(rows: Cash[], allRows = rows, sets: Record<number, number> = {}) {
  const originals = new Map(allRows.map(c => [c.id, c]))
  const lines = [
    [
      '流水',
      '交易时间',
      '交易号',
      '原付款流水',
      '原付款日期',
      '原报销单',
      '同次采购首单',
      '接码预留编号',
      '扣费核对编号',
      '商家',
      '商家单号',
      '批次',
      '收款方',
      '付款方',
      '经办人',
      '项目',
      '币种',
      '付款',
      '其中手续费（已含）',
      '退款',
      '净支出',
      '凭证引用',
      '附件编号',
      '报销单',
      '报销状态',
      '列单时间',
      '结清时间'
    ],
    ...rows.map((c) => [
      c.id,
      dateTime(c.occurred_at),
      c.transaction_no,
      c.refund_of,
      c.refund_of ? dateTime(originals.get(c.refund_of)?.occurred_at) : '',
      c.refund_of ? originals.get(c.refund_of)?.claim_id : '',
      sets[c.order_id],
      c.refund_hold_id,
      c.refund_review_id,
      c.shop,
      c.merchant_order,
      c.order_id,
      c.payee,
      names[c.payer],
      c.operator_name,
      c.project,
      c.currency,
      c.refund_of ? '' : (c.amount / 100).toFixed(2),
      c.payment_fee ?? '',
      c.refund_of ? (c.amount / 100).toFixed(2) : '',
      cashNet([c]) / 100,
      c.voucher,
      c.files.join(' '),
      c.claim_id,
      expenseState(c),
      c.issued_at ? dateTime(c.issued_at) : '',
      c.settled_at ? dateTime(c.settled_at) : ''
    ])
  ]
  return '\uFEFF' + lines.map((row) => row.map(csvCell).join(',')).join('\r\n')
}
