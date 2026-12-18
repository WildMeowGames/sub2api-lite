import { names, phoneDelivery, phoneReason } from '@/api/purchaseBook'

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
  local?: Record<string, string>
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
  ...names,
  cashier_check: '核对购买信息', cashier_order: '创建商家订单', cashier_status: '同步支付状态',
  cashier_result: '读取本次付款结果', cashier_unknown: '下单结果未确认，已停止重复提交',
  cashier_link: '付款链接缺失或无效', cashier_open: '已有同商品订单', cashier_manual: '请核对原单',
  cashier_pending: '等待扫码付款', cashier_paid: '商家确认付款', cashier_refunded: '商家已退款',
  cashier_syncing: '商家正在更新结果', cashier_closed: '商家已关单', cashier_received: '商家返回待核对',
  profile_unavailable: '无法读取购买资料', checkout_input: '购买资料或选项待补充',
  quantity_changed: '库存或限购有变化', payment_unavailable: '支付方式不可用', price_changed: '整单金额有变化',
  partial_feed: '部分报价需要更新', quote_total: '查询整单应付', quote_unconfirmed: '暂未确认整单金额', product_detail: '查询商品', payment_methods: '查询支付方式', market_offers: '刷新报价',
  market_trend: '刷新行情', review: '账号回看', compare: '降智分析', load_gap: '并发采集缺口',
  save_lookup: '保存商家询价进度', restore_lookup: '重启后恢复商家询价',
  load_write: '保存并发采样', week_capture: '七日质量采样', upload_voucher: '上传凭证',
  voucher_pack: '下载凭证包', save_profile: '保存采购资料', quota_write: '保存额度记录',
  job_state: '授权状态', claim_job: '领取授权任务', save_job: '保存授权结果', hold_state: '权益占用',
  phone_review: '接码扣费与交付核对', owner: '本人核对', manual_review: '人工核对', no_delivery: '未收到交付', rejected: '服务方拒绝', unexpected: '其他异常',
  delivery_check: '核对收货', applied: '已核对入库', superseded: '已被新回执替代', withdrawn: '已撤回确认',
  delivery_adjustment: '退款后调整应交付份数',
  checkout_state: '商家结算进度', identified: '已记录原单', not_ordered: '已核实未下单',
  purchase_link: '关联同次采购', checkout_review: '结算前核对', phone_refund: '接码单份退款',
  browser: '浏览器', browser_request: '浏览器未收到结果', receipt_parse: '识别回执摘要',
  parsed: '已识别，待本人核对', ambiguous_receipt: '同一摘要包含不同订单信息', receipt_no_reference: '未识别到订单号或交易号',
  receipt_too_long: '摘要过长', receipt_delivery_overflow: '交付超过成交数量', receipt_invalid: '回执识别异常',
  receipt_wrong_order: '商家单号不匹配', receipt_wrong_transaction: '付款交易号不匹配',
  bill_parse: '识别单笔付款账单', bill_unpaid: '账单未确认支付成功', bill_conflict: '账单与商家回执不符',
  bill_incomplete: '缺少交易号或实付金额',
  browser_timeout: '浏览器等待超时', browser_offline: '浏览器离线', browser_network: '未收到响应，需核对服务端结果',
  invalid_fields: '表单校验失败',
  authorization_url: '生成授权链接', exchange_identity: '核对授权回调', apply_identity: '更新账号身份',
  create_account: '添加账号', verify_renewal: '验证续期信息', manual_renewal: '手动续期', import_identity: '导入身份',
  verify_quota: '复查额度', verify_identity: '复核账号状态', load_identity: '读取账号身份', renew_identity: '后台续期',
  lease_recovered: '重启或超时后接续', manual_authorization: '缺少可续期凭据，等待本人授权',
  stale_attempt: '任务已更新，忽略迟到结果', client_left: '客户端已断开，请核对操作结果',
  handler_panic: '服务处理异常中断', account_read: '账号读取失败', ineligible: '当前账号不适用',
  already_changed: '已由其他请求完成更新', access_token: '访问令牌', refresh_token: '续期令牌',
  account_id: '账号标识', email: '邮箱',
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
  action: '相关操作', parser_version: '识别版本', lines: '摘要行数', recognized: '识别到的字段',
  payment_state: '付款状态', page_amount: '页面金额', paid_at: '支付时间', payment_fee: '手续费',
  shop: '商家', merchant_order: '商家订单号', transaction_no: '交易号', account_name: '账号名称',
  email: '邮箱', service_ref: '服务流水号', unit_label: '库存标识',
  observed_at: '结果发生时间', elapsed_ms: '核对用时 (ms)', billing: '扣费状态', delivery_result: '实际交付', review_id: '核对编号',
  previous_review: '上次核对编号', previous_delivery: '上次交付状态',
  job_status: '原授权任务状态', void_at: '作废时间', expires_at: '到期时间',
  checkout_id: '结算记录编号',
  remaining_minor: '该份剩余成本（最小货币单位）',
  previous_quantity: '原未发货退回份数', due_quantity: '应交付份数', refunded_minor: '累计退款（最小货币单位）',
  changed: '与原计划有差异', planned_minor: '原计划金额（最小货币单位）', quoted_minor: '复核金额（最小货币单位）', currency: '币种',
  first_order: '同次采购首单', related_order: '关联采购单',
  origin: '任务来源', budget_ms: '单次处理时限 (ms)', error_type: '异常类型', error_code: '错误码',
  failure_at: '报错位置', returned: '已返回字段', missing: '缺少字段', expected_delivered: '提交前已入库',
  offset: '报价起始位置', quoted_total: '整单应付（分）', quoted_fee: '报价手续费（元）', method: '支付方式', duration_ms: '耗时 (ms)', http_status: 'HTTP 状态', source: '来源', item: '商品编号', attempt: '尝试次数',
  retry_ms: '重试间隔 (ms)', unit_id: '库存编号', quantity: '数量', claim_id: '报销单', result_id: '结果编号',
  receipt_id: '回执编号', cash_id: '流水编号', hold_id: '预留编号', refund_of: '原付款', count: '记录数',
  minimum: '最低购买量', maximum: '可购库存', unit_price: '单价（分）', methods: '可用支付方式',
  amount: '金额（最小货币单位）', previous_amount: '原金额（最小货币单位）', before: '原状态', after: '新状态',
  delivery_target: '累计收货', revision: '收货确认版本', delivered: '交付份数', interval_minutes: '检测间隔（分钟）', until: '截止时间', model: '检测模型',
  version: '检测版本', lookup_trace: '商家查询记录'
}

export function displayValue(key: string, value: string | number | string[], step?: string) {
  if (key === 'changed') return String(value) === 'true' ? '是' : '否'
  if (key === 'before' || key === 'after') {
    if (step === 'delivery_check' && value === 'waiting') return '待核对付款'
    if (step === 'receipt_state' && value === 'paid') return '已支付'
    if (step === 'checkout_state' && value === 'paid') return '已核对付款'
    if (step === 'checkout_state' && value === 'unconfirmed') return '结算待核对'
  }
  if (['observed_at', 'void_at', 'expires_at'].includes(key)) return new Date(String(value)).toLocaleString('sv-SE')
  if (key === 'delivery_result' || key === 'previous_delivery') return phoneDelivery[String(value) as keyof typeof phoneDelivery] || String(value)
  if (key === 'billing') return ({ used: '已扣费', released: '未扣费', uncertain: '扣费待核对' } as Record<string, string>)[String(value)] || String(value)
  if (key === 'action') return labels[String(value)] || String(value)
  if (key === 'recognized' && Array.isArray(value)) return value.map(v => v === 'amount' ? '实付' : fieldLabels[v] || v).join('、')
  if (Array.isArray(value)) return value.map(v => labels[v] || v).join('、')
  if (!['source', 'before', 'after', 'method', 'origin', 'job_status'].includes(key)) return String(value)
  return labels[value] || String(value)
}

export function summary(event: OperationEntry) {
  const v = event.info
  const parts: string[] = []
  if (v.action) parts.push(displayValue('action', v.action))
  if (v.source) parts.push(displayValue('source', v.source))
  if (v.item) parts.push(String(v.item))
  if (v.after) {
    const to = displayValue('after', v.after, event.step)
    parts.push(v.before ? displayValue('before', v.before, event.step) + ' → ' + to : to)
  }
  if (v.billing) parts.push(displayValue('billing', v.billing))
  if (v.delivery_result) parts.push(displayValue('delivery_result', v.delivery_result))
  if (event.reason) parts.push((event.step === 'phone_review' && phoneReason[event.reason as keyof typeof phoneReason]) || labels[event.reason] || event.reason)
  if (v.error_code) parts.push(String(v.error_code))
  if (v.delivery_target != null) parts.push('累计收货 ' + v.delivery_target + ' 份')
  if (v.due_quantity != null) parts.push('应交付 ' + v.due_quantity + ' 份')
  if (v.quantity != null) parts.push((event.step === 'delivery_check' ? '新增 ' :
    event.step === 'delivery_adjustment' ? '未发货已退 ' : '') + v.quantity + ' 份')
  if (v.method) parts.push(displayValue('method', v.method))
  if (v.quoted_total) parts.push('应付 ¥' + (Number(v.quoted_total) / 100).toFixed(2))
  if (event.step === 'phone_refund') parts.push('权益 #' + v.unit_id + ' · 退回 ' + v.currency + ' ' + (Number(v.amount) / 100).toFixed(2))
  if (event.step === 'checkout_review') parts.push(v.quoted_minor == null ? '商家页核对' :
    '结算前报价 ' + v.currency + ' ' + (Number(v.quoted_minor) / 100).toFixed(2))
  if (v.attempt) parts.push('第 ' + v.attempt + ' 次')
  if (v.http_status) parts.push('HTTP ' + v.http_status)
  if (v.retry_ms) parts.push(Number(v.retry_ms) / 1000 + ' 秒后重试')
  return parts.join(' · ') || '—'
}

export function diagnosticRow(row: OperationEntry) {
  // Current owner/ledger references are displayed separately from the event.
  // The exported event remains an immutable record of what happened then.
  const { local: _local, ...event } = row
  return event
}
