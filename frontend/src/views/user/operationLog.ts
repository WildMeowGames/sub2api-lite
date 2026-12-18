import { names } from '@/api/purchaseBook'

export interface OperationEntry {
  id: number
  occurred_at: string
  trace_id: string
  scope: string
  step: string
  outcome: string
  reason: string
  account_id?: number
  order_id?: number
  job_id?: number
  info: Record<string, number | string | string[]>
}

export const scopes: Record<string, string> = {
  account: '账号与检测', market: '商家查询', purchase: '采购与回执', inventory: '库存',
  authorization: '授权', finance: '费用与报销', analysis: '采集与分析'
}
export const outcomes: Record<string, string> = {
  problems: '仅看异常与重试', failed: '失败', attention: '需关注', retry: '自动重试',
  started: '已发起', ok: '已记录', replay: '复用原结果'
}
export const labels: Record<string, string> = {
  ...names, partial_feed: '部分报价需要更新', quote_total: '查询整单应付', quote_unconfirmed: '暂未确认整单金额', product_detail: '查询商品', payment_methods: '查询支付方式', market_offers: '刷新报价',
  market_trend: '刷新行情', review: '账号回看', compare: '降智分析', load_gap: '并发采集缺口',
  load_write: '保存并发采样', week_capture: '七日质量采样', upload_voucher: '上传凭证',
  voucher_pack: '下载凭证包', save_profile: '保存采购资料', quota_write: '保存额度记录',
  job_state: '授权状态', claim_job: '领取授权任务', save_job: '保存授权结果', hold_state: '权益占用',
  receipt_state: '收到回执', payment_posted: '付款入账', refund_posted: '退款入账',
  amount_changed: '实付变更', claim_line: '流水列入报销单', account: '账号变动', check: '降智检测',
  check_skipped: '检测未写入', auth: '认证状态', schedule: '调度状态', quota_query: '额度查询',
  purchase: '来源变动', reauth: '重新授权', rate_limit: '限流', restricted: '临时禁调', overload: '过载',
  storage: '数据库操作失败', request_failed: '请求失败', invalid_input: '参数有误', unknown_action: '未知操作',
  timeout: '连接超时', throttled: '请求受限', merchant_http: '商家响应异常', invalid_response: '响应格式异常',
  verification_required: '商家要求本人验证，已停止重试', merchant_rejected: '商家未返回有效数据', busy: '已有任务执行中', changed: '账号或检测结果已变化',
  settings_changed: '检测设置已变化', unavailable: '当前不可用', audio_accepted: '接受音频输入',
  audio_unsupported: '拒绝音频输入', automatic_check: '自动检测', manual_check: '手动检测',
  transport: '网络传输中断', forbidden: '拒绝访问', upstream: '上游异常', no_data: '缺少数据',
  system: '系统', local: '本机', quota: '额度刷新', business: '业务请求', expiry: '到期',
  limited: '受限', clear: '已解除', healthy: '正常', degraded: '降智', inconclusive: '待确认',
  active: '正常', error: '异常', added: '已添加', enabled: '可调度', manual: '手动暂停',
  renewed: '已续期', available: '可用', exhausted: '已用尽', reset: '已重置', ok: '正常',
  '5h': '5h 额度', '7d': '7d 额度', '401': '认证失效 (401)', 'chatgpt-plus': '账号报价',
  'openai-phone-verification': '接码报价'
}
export const fieldLabels: Record<string, string> = {
  offset: '报价起始位置', quoted_total: '整单应付（分）', quoted_fee: '报价手续费（元）', method: '支付方式', duration_ms: '耗时 (ms)', http_status: 'HTTP 状态', source: '来源', item: '商品编号', attempt: '尝试次数',
  retry_ms: '重试间隔 (ms)', unit_id: '库存编号', quantity: '数量', claim_id: '报销单', result_id: '结果编号',
  receipt_id: '回执编号', cash_id: '流水编号', hold_id: '预留编号', refund_of: '原付款', count: '记录数',
  minimum: '最低购买量', maximum: '可购库存', unit_price: '单价（分）', methods: '可用支付方式',
  amount: '金额（最小货币单位）', previous_amount: '原金额（最小货币单位）', before: '原状态', after: '新状态',
  delivered: '交付份数', interval_minutes: '检测间隔（分钟）', until: '截止时间', model: '检测模型',
  version: '检测版本', lookup_trace: '商家查询记录'
}

export function displayValue(key: string, value: string | number | string[]) {
  if (Array.isArray(value)) return value.map(v => names[v] || v).join('、')
  if (!['source', 'before', 'after', 'method'].includes(key)) return String(value)
  return labels[value] || String(value)
}

export function summary(event: OperationEntry) {
  const v = event.info
  const parts: string[] = []
  if (v.source) parts.push(displayValue('source', v.source))
  if (v.item) parts.push(String(v.item))
  if (v.after) {
    const to = event.step === 'receipt_state' && v.after === 'paid' ? '已支付' : displayValue('after', v.after)
    parts.push(v.before ? displayValue('before', v.before) + ' → ' + to : to)
  }
  if (event.reason) parts.push(labels[event.reason] || event.reason)
  if (v.quantity != null) parts.push(v.quantity + ' 份')
  if (v.method) parts.push(displayValue('method', v.method))
  if (v.quoted_total) parts.push('应付 ¥' + (Number(v.quoted_total) / 100).toFixed(2))
  if (v.attempt) parts.push('第 ' + v.attempt + ' 次')
  if (v.http_status) parts.push('HTTP ' + v.http_status)
  if (v.retry_ms) parts.push(Number(v.retry_ms) / 1000 + ' 秒后重试')
  return parts.join(' · ') || '—'
}
