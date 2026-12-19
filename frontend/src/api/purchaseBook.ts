import { apiClient } from './client'
import { observeRequestFailure } from './clientObservations'
import { trackWrite } from './writeRecovery'

export type Product = 'account' | 'phone'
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
  used: number
  unit_price: number | null
  method: string
  status: string
  merchant_order: string | null
  paid_at: string | null
  created_at: string
  payment_id: number
  paid: number | null
}
export interface DeletedOrder extends Order {
  deleted_at: string
  deletion_id: string
}
export interface Stock {
  id: number
  order_id: number
  ordinal: number
  product: Product
  shop: string
  merchant_id: number
  label: string
  suggested_name?: string | null
  phone_verified?: boolean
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
  phone_cost?: number
  total_cost?: number
  phone_orders?: number[] | null
}
export interface Cash {
  payment_fee?: number | null
  id: number
  order_id: number
  merchant_order: string | null
  transaction_no: string | null
  method: string
  currency: string
  amount: number
  shop: string
  occurred_at: string
}
export interface Job {
  phase?: string
  batch_id?: string | null
  retry_at?: string | null
  attempts?: number
  id: number
  unit_id: number
  account_id: number
  proposed_name: string
  status: string
  reason: string
  updated_at: string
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
  deletion?: import('./admin/accountAudio').AccessSnapshot | null
  ever_degraded: boolean
  created_at: string
}
export interface Books {
  delivery_units?: Record<number, boolean>
  source_history?: Record<number, { degraded_at?: string; removed_at?: string; upstream_at?: string }>
  phone_attribution?: Record<number, {
    target_unit: number | null
    charged_at: string
    reason: 'task' | 'time' | 'no_owner' | 'no_source' | 'currency'
  }>
  receipts: { id: number; order_id: number; delivered: number | null }[]
  holds: Hold[]
  phone_reviews?: PhoneReview[]
  week: Record<number, string>
  week_details?: Record<number, { as_of: string; event_id?: number; observed_at?: string; kind?: string; result?: string }>
  orders: Order[]
  deleted_orders?: DeletedOrder[]
  stock: Stock[]
  cash: Cash[]
  jobs: Job[]
  accounts: Owner[]
}
export interface Edit {
  action: string
  order?: Order
  stock?: Stock
  cash?: Cash
  job?: Job
  hold?: Hold
  owner?: Owner
}
export const names: Record<string, string> = {
  account: '账号',
  phone: '接码权益',
  wechat: '微信',
  alipay: '支付宝',
  other: '其他',
  pending: '待付款',
  review: '待核对',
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
  recorded: '已记账',
  delivered: '已入库',
  ready: '可用',
  used: '已使用',
  reserved: '已预留',
  expired: '已过期',
  void: '已作废',
  waiting: '待处理',
  login: '排队登录', login_material: '补充登录资料',
  relogin: '转入自动补登', login_queued: '排队登录', login_retry: '等待自动重试', login_changed: '已跳过过时登录结果', renew_start: '检查授权',
  login_start: '正在打开登录页', login_email: '填写邮箱', login_password: '密码登录', login_totp: '验证 2FA',
  login_consent: '确认授权', login_response: '登录响应', login_exchange: '保存授权', login_complete: '登录完成', login_failed: '登录失败',
  login_use_password: '切换密码登录', login_totp_method: '选择验证器', login_workspace: '选择个人工作区',
  login_diagnostic: '登录异常详情', claim_login: '领取登录任务', save_login: '保存登录结果',
  login_credentials_missing: '缺少登录资料，请补充邮箱----密码----2FA', login_runtime: '登录执行器未就绪',
  password_rejected: '密码不正确', totp_rejected: '2FA 验证失败', totp_missing: '缺少 2FA 密钥', invalid_totp: '2FA 密钥格式有误',
  phone_verification_required: '需要短信验证', email_verification_required: '需要邮箱验证码',
  security_check: '需要真人验证', workspace_required: '需要选择工作区', account_deactivated: '上游已停用',
  region_unsupported: '登录出口所在地区不受支持，请检查全局代理',
  proxy_unreachable: '无法连接全局 HTTP 代理，请检查主机和端口', login_forbidden: '授权站点拒绝访问（403）',
  login_rejected: '登录被拒绝', callback_invalid: '登录回调无效', login_exchange_failed: '授权保存失败',
  login_page_changed: '登录页面有变化',
  account_deleted: '上游已删除',
  banned: '已封禁', verification: '需二验',
  '401': '认证失败（401）',
  inventory_imported: '已手动关联',
  done: '已完成',
  skipped: '已跳过',
  paused: '已暂停',
  failed: '失败',
  renew: '待续期',
  checking: '处理中',
  verify: '待复查',
  verified: '已核实',
  removed: '本地移除',
  record_purchase: '登记采购',
  delete_purchase: '删除采购',
  restore_purchase: '恢复采购',
  purge_purchase: '彻底删除采购',
  purchase_deleted: '原采购已删除',
  deliver: '确认交付',
  reserve: '预留账号',
  bind: '关联本人账号',
  rebind: '更正归属',
  unbind: '解除错误归属',
  correct: '更正实付金额',
  consume: '登记实际消耗',
  cancel: '取消本地订单',
  upstream_removed: '已封禁',
  pause: '暂停',
  skip: '跳过并释放',
  resume: '继续',
  retry: '重试',
  no_data: '上游未返回额度', busy: '已有续期任务正在处理', tls: '证书校验失败',
  proxy: '代理异常', dns: '域名解析失败', timeout: '连接超时', interrupted: '处理已中断',
  throttled: '请求受限', transport: '网络连接中断', upstream: '上游异常', forbidden: '上游拒绝访问',
  changed: '账号或凭据已变化',
  network: '网络或代理异常',
  authorization: '转入自动登录',
  identity: '身份不匹配',
  unconfirmed: '需要核对结果'
}
export const money = (v: number | null | undefined, currency: string) =>
  v == null ? '未记录' : (currency === 'CNY' ? '¥' : currency + ' ') + (v / 100).toFixed(2)
export const dateTime = (s?: string | null) => (s ? new Date(s).toLocaleString('sv-SE').slice(0, 16) : '—')
export const bookAPI = {
  async delivery(unit: number) {
    return (await apiClient.post<{ content: string }>('/procurement/delivery/' + unit, {})).data.content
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
  }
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
