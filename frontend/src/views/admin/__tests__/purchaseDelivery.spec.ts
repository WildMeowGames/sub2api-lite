import { describe, expect, it } from 'vitest'
import { parseDelivery, purchaseDestination } from '../purchaseDelivery'

describe('整段交付内容', () => {
  it('无标题的十份账号只按四个横线识别，忽略空行和末尾教程', () => {
    const lines = Array.from({length: 10}, (_, i) => 'sample-' + i + '----second----third')
    const text = '"' + lines.join('\r\n\r\n') + '\r\n发货格式是：邮箱----密码----2fa 教程: 示例"'
    expect(parseDelivery(text, 'account')).toEqual({ items: lines, invalidLines: [] })
  })
  it('不把说明、双横线、缺失字段或多余字段算进数量', () => {
    const text = '=== 使用说明 ===\n发货格式：账户----密码----2fa\n=== 卡密内容 ===\na--b--c\na----b----c\na----b----\na----b----c----d'
    expect(parseDelivery(text, 'account')).toEqual({ items: ['a----b----c'], invalidLines: [4,6,7] })
    expect(parseDelivery('发货格式是：A----B----C\n邮箱----密码----2fa', 'account').items).toEqual([])
  })
  it('接码正文每行一份，跳过说明，允许任意域名、不同长度或纯文本', () => {
    const lines = Array.from({length: 15}, (_, i) => 'https://example.invalid/demo/' + i)
    expect(parseDelivery('=== 使用说明 ===\nhttps://example.invalid/docs\n=== 卡密内容 ===\n' +
      lines.join('\r\n'), 'phone').items).toEqual(lines)
    expect(parseDelivery(' short \n\n other code\nhttps://example.invalid/1', 'phone').items)
      .toEqual(['short', 'other code', 'https://example.invalid/1'])
    expect(parseDelivery('=== 卡密内容 ===\n\n', 'phone').items).toEqual([])
    expect(parseDelivery('text', 'fee').items).toEqual([])
  })
  it('登记成功打开当前批次的库存，共用费用返回采购单', () => {
    expect(purchaseDestination(8, 'account')).toEqual({ view: 'stock', order: 8 })
    expect(purchaseDestination(5, 'phone')).toEqual({ view: 'stock', order: 5 })
    expect(purchaseDestination(3, 'fee')).toEqual({ view: 'orders', order: 3 })
  })
})
