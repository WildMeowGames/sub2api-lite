import type { CheckoutAttempt, DeliveryCheck, Order, Receipt } from '@/api/purchaseBook'

export const paymentLabels: Record<Receipt['payment_state'], string> = {
  unknown: '待核实',
  pending: '待支付',
  paid: '已支付',
  closed: '已关闭',
  refunded: '已退款'
}

export function deliveryLabel(check?: DeliveryCheck) {
  if (!check) return ''
  switch (check.state) {
    case 'waiting': return '已确认收货，待核对付款'
    case 'applied': return check.added ? '本次已入库 ' + check.added + ' 份' : '已核对，无需补入'
    case 'withdrawn': return '已撤回收货确认'
    case 'superseded': return '新回执已替代此确认'
  }
}

export const orderPhase = (o: Order, attempt?: CheckoutAttempt) =>
  o.status === 'pending' && (o.merchant_order || attempt?.state === 'unconfirmed') ? 'review' : o.status

export const localTime = (s?: string | null) => {
  const d = s ? new Date(s) : new Date()
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 19)
}

export interface ReceiptFields {
  merchant_order: string
  transaction_no: string
  payment_state: Receipt['payment_state']
  page_amount: string
  amount: string
  payment_fee: string
  quantity: string
  delivered: string
  method: string
  paid_at: string
}

export class ReceiptError extends Error {
  constructor(readonly reason: string, message: string) {
    super(message)
  }
}

// Parse only explicitly labelled order metadata in the browser. Never persist
// the clipboard, an entire success page, customer details or delivered goods.
export function readReceipt(text: string, recognized?: Set<string>): Partial<ReceiptFields> {
  if (text.length > 32000) throw new ReceiptError('receipt_too_long', '请只复制一笔订单的付款摘要')
  const fields: Partial<ReceiptFields> = {}
  const add = <K extends keyof ReceiptFields>(key: K, value: ReceiptFields[K]) => {
    recognized?.add(key)
    if (fields[key] && fields[key] !== value) throw new ReceiptError('ambiguous_receipt', '发现不同的订单信息，请每次只粘贴一笔订单')
    fields[key] = value
  }
  // Merchants show both pending and paid orders in the same detail view.
  // A page total is useful for comparison, even when payment is unconfirmed.
  let reportedActual = ''
  let successTime = false
  const lines = text
    .split(/\r?\n|\r/)
    .map((s) => s.replace(/[\u200b\ufeff]/g, '').trim())
    .filter(Boolean)
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    const shipment = /^(?:您购买的卡密[：:\s]*(?:共?\s*\d{1,5}\s*张[，,、\s]*)?)?已发货\s*[:：]?\s*(\d{1,5})\s*(?:张|件|个|份)(?:[，,、\s].*)?$/.exec(line)
    if (shipment) add('delivered', shipment[1])
    // Never interpret text inside a delivery, login details or seller notes
    // as receipt metadata, even if it looks like a labelled payment.
    if (/^(?:您购买的卡密|发货内容|发货说明|商家发货信息|卡密|账号密码)(?:[\s:：（(]|$)/.test(line)) {
      // Still reject a second order after the delivery. Do not extract any
      // values from that section or mix them into the first order.
      if (lines.slice(i + 1).some(s => /^(?:商家订单号|商户订单号|订单号|订单编号)(?:[\s:：]|$)/.test(s)))
        throw new ReceiptError('ambiguous_receipt', '发现不同的订单信息，请每次只粘贴一笔订单')
      break
    }
    const pair =
      /^(商家订单号|商户订单号|订单号|订单编号|交易号|交易单号|支付流水号|支付交易号|微信支付订单号|微信支付交易号|支付宝交易号|支付手续费|交易手续费|手续费|支付金额|付款金额|实付金额|实付|实际支付|订单实际金额|订单金额|合计应付|支付方式|付款方式|购买数量|商品数量|数量|已发货数量|已交付数量|已发货|支付成功时间|支付时间|付款时间|支付状态|付款状态|订单状态)(?:[\s:：]+(.*)|$)/.exec(line)
    if (!pair) continue
    const key = pair[1],
      value = (pair[2] || lines[i + 1] || '').trim()
    if (/^(商家订单号|商户订单号|订单号|订单编号)$/.test(key)) {
      const id = /^([A-Za-z0-9_-]{3,128})(?:\s+复制)?$/.exec(value)
      if (id) add('merchant_order', id[1])
    } else if (/(?:交易号|交易单号|流水号|微信支付订单号)$/.test(key)) {
      const id = /^([A-Za-z0-9_-]{3,128})(?:\s+复制)?$/.exec(value)
      if (id) {
        add('transaction_no', id[1])
        if (key.startsWith('微信支付')) add('method', 'wechat')
        if (key.startsWith('支付宝')) add('method', 'alipay')
      }
    } else if (key.endsWith('手续费')) {
      const charge = /^(?:¥|￥|CNY)?\s*(\d{1,10}(?:\.\d{1,6})?)\s*元?$/i.exec(value)
      if (charge) add('payment_fee', charge[1])
    } else if (/金额|实付|实际支付|合计应付/.test(key)) {
      const amount = /^(?:¥|￥|CNY)?\s*(\d{1,10}(?:\.\d{1,2})?)\s*元?$/i.exec(value)
      if (!amount) continue
      if (['订单金额', '合计应付', '订单实际金额'].includes(key)) {
        add('page_amount', amount[1])
        if (key === '订单实际金额') reportedActual = amount[1]
      } else if (Number(amount[1]) > 0) add('amount', amount[1])
    } else if (key.endsWith('方式')) {
      if (/^微信(支付|扫码)?$/.test(value)) add('method', 'wechat')
      if (/^支付宝(支付|扫码)?$/.test(value)) add('method', 'alipay')
    } else if (key.endsWith('数量') || key === '已发货') {
      const qty = /^[×xX]?\s*(\d{1,5})\s*(?:个|份|件|张)?$/.exec(value)
      if (qty) add(key.startsWith('已') ? 'delivered' : 'quantity', qty[1])
    } else if (key.endsWith('时间')) {
      const match = /^(\d{4}[-/]\d{2}[-/]\d{2})[ T](\d{2}:\d{2})(:\d{2})?$/.exec(value)
      if (match) {
        const time = match[1].replace(/\//g, '-') + 'T' + match[2] + (match[3] || ':00')
        if (Number.isFinite(Date.parse(time)) && localTime(time) === time) {
          add('paid_at', time)
          if (key === '支付成功时间') successTime = true
        }
      }
    } else if (key.endsWith('状态')) {
      if (/^(支付成功|付款成功|已支付|已付款|买家已付款|交易成功)$/.test(value)) add('payment_state', 'paid')
      if (/^(未支付|未付款|待支付|待付款|尚未付款|等待买家付款)$/.test(value)) add('payment_state', 'pending')
      if (/^(交易关闭|订单关闭|订单已关闭|已关闭|已取消)$/.test(value)) add('payment_state', 'closed')
      if (/^(已退款|订单已退款|订单已全额退款|退款成功)$/.test(value)) add('payment_state', 'refunded')
    }
  }
  if (!fields.merchant_order && !fields.transaction_no) throw new ReceiptError('receipt_no_reference', '未识别到订单号或交易号，请手动填写')
  if (successTime && !fields.payment_state) add('payment_state', 'paid')
  if (reportedActual && Number(reportedActual) > 0 && fields.payment_state === 'paid') add('amount', reportedActual)
  if (fields.quantity && fields.delivered && Number(fields.delivered) > Number(fields.quantity))
    throw new ReceiptError('receipt_delivery_overflow', '交付数量大于购买数量，请核对当前订单')
  return fields
}
