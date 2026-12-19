import { chromium } from 'playwright-core'
import { createHmac } from 'node:crypto'
import { pathToFileURL } from 'node:url'

export function totp(secret, now = Date.now()) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  let bits = ''
  for (const char of secret.toUpperCase().replace(/[\s=]/g, '')) {
    const value = alphabet.indexOf(char)
    if (value < 0) throw new Error('invalid_totp')
    bits += value.toString(2).padStart(5, '0')
  }
  const key = Buffer.from((bits.match(/.{8}/g) || []).map(byte => parseInt(byte, 2)))
  if (!key.length) throw new Error('invalid_totp')
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(Math.floor(now / 30000)))
  const hash = createHmac('sha1', key).update(counter).digest()
  return ((hash.readUInt32BE(hash.at(-1) & 15) & 0x7fffffff) % 1000000).toString().padStart(6, '0')
}

export function loginError(payload) {
  const error = payload?.error
  const code = typeof error === 'string' ? error : error?.code || payload?.code || error?.type
  return ({
    account_deleted: 'account_deleted', account_deactivated: 'account_deactivated',
    incorrect_password: 'password_rejected', invalid_password: 'password_rejected',
    invalid_otp: 'totp_rejected', invalid_totp: 'totp_rejected',
    phone_verification_required: 'phone_verification_required',
    email_verification_required: 'email_verification_required',
    too_many_requests: 'throttled', rate_limit_exceeded: 'throttled',
    unsupported_country_region_territory: 'region_unsupported',
    security_check_required: 'security_check', challenge_required: 'security_check'
  })[code]
}

// This function runs in the login page. Return only the fields needed to choose
// the next form, without copying page contents into the job log.
function loginPage({ after }) {
  const visible = el => el && el.getClientRects().length && getComputedStyle(el).visibility !== 'hidden'
  const input = selector => [...document.querySelectorAll(selector)].find(visible)
  const path = location.pathname
  const text = document.body?.innerText || ''
  let kind = ''
  if (/verify you are human|checking your browser|完成安全验证|验证您是真人/i.test(text) || input('iframe[src*="challenges.cloudflare.com"],iframe[src*="captcha"]')) kind = 'security_check'
  else if (/incorrect password|invalid password|密码不正确|密码错误/i.test(text)) kind = 'password_rejected'
  else if (/invalid (code|otp)|incorrect code|验证码错误|验证码不正确/i.test(text)) kind = 'totp_rejected'
  else if (/add.phone|phone.verification|verify.phone/.test(path) || !/mfa|totp/.test(path) && input('input[type="tel"]:not([autocomplete="one-time-code"]):not([name="code"])')) kind = 'phone_verification_required'
  else if (/email.verification/.test(path)) kind = [...document.querySelectorAll('a,button')].some(el => visible(el) && /(?:use|continue|log in|sign in)\s+(?:with\s+)?(?:a\s+)?password|(?:使用|通过|改用)密码|密码登录/i.test(el.innerText)) ? 'use_password' : 'email_verification_required'
  else if (input('input[type="password"]')) kind = 'password'
  else if (input('input[autocomplete="one-time-code"],input[name="code"],input[name="totp"],input[inputmode="numeric"],input[maxlength="1"]')) kind = 'totp'
  else if (input('input[type="email"],input[name="username"],input[name="email"]')) kind = 'email'
  else if (/mfa|two.factor/.test(path) && [...document.querySelectorAll('button,a')].some(el => visible(el) && /authenticator|身份验证器|验证器应用/i.test(el.innerText))) kind = 'totp_method'
  else if (/consent|authorize/.test(path) && [...document.querySelectorAll('button')].some(el => visible(el) && /continue|allow|accept|继续|允许|同意/i.test(el.innerText))) kind = 'consent'
  else if (/workspace|select.*account/.test(path)) kind = 'workspace'
  if (!kind) return false
  const key = `${kind}:${path}`
  return key === after ? false : { kind, key }
}

export async function completeLogin(input, report = () => {}, options = {}) {
  const launch = { headless: process.env.LITE_LOGIN_HEADLESS !== '0', ...options.launch }
  if (process.env.LITE_LOGIN_BROWSER) launch.executablePath = process.env.LITE_LOGIN_BROWSER
  if (input.proxy_url) {
    const proxy = new URL(input.proxy_url)
    launch.proxy = { server: `${proxy.protocol}//${proxy.host}` }
    if (proxy.username) launch.proxy.username = decodeURIComponent(proxy.username)
    if (proxy.password) launch.proxy.password = decodeURIComponent(proxy.password)
  }
  let browser, page
  try { browser = await chromium.launch(launch) } catch (error) {
    report({ step: 'login_diagnostic', error_type: error.name })
    throw new Error('login_runtime')
  }
  try {
    const context = await browser.newContext()
    page = await context.newPage()
    page.setDefaultTimeout(options.timeout || 90000)
    let finished = false
    let fail
    const failure = new Promise((_, reject) => { fail = reject })
    let complete
    const callback = new Promise(resolve => { complete = resolve })
    const redirect = new URL(input.redirect_uri)
    // Observe navigation requests because HTTP redirects can reach the callback
    // without passing through Playwright's route handler.
    page.on('request', request => {
      if (!request.isNavigationRequest() || request.frame() !== page.mainFrame()) return
      const url = new URL(request.url())
      if (url.origin !== redirect.origin || url.pathname !== redirect.pathname) return
      const state = new URL(input.authorize_url).searchParams.get('state')
      if (url.searchParams.get('state') !== state || !url.searchParams.get('code')) {
        fail(new Error('callback_invalid'))
      } else {
        finished = true
        complete({ code: url.searchParams.get('code'), state })
      }
    })
    page.on('requestfailed', request => {
      if (finished || !request.isNavigationRequest() || request.frame() !== page.mainFrame()) return
      const error = request.failure()?.errorText || ''
      if (error === 'net::ERR_ABORTED') return
      report({ step: 'login_diagnostic', path: new URL(request.url()).pathname,
        error_code: error.match(/ERR_[A-Z_]+/)?.[0] })
      fail(new Error(/ERR_PROXY_CONNECTION_FAILED|ERR_TUNNEL_CONNECTION_FAILED|ERR_NO_SUPPORTED_PROXIES/.test(error) ? 'proxy_unreachable' : 'network'))
    })
    page.on('response', async response => {
      const url = new URL(response.url())
      if (url.origin !== new URL(input.authorize_url).origin) return
      const status = response.status()
      if (response.headers()['cf-mitigated'] === 'challenge') {
        report({ step: 'login_response', path: url.pathname, status })
        fail(new Error('security_check'))
        return
      }
      if (!url.pathname.startsWith('/api/accounts/') && url.pathname !== new URL(input.authorize_url).pathname) return
      let reason, error_code, error_type
      if (response.headers()['content-type']?.includes('json')) {
        try {
          const payload = await response.json()
          reason = loginError(payload)
          const error = payload?.error
          const code = typeof error === 'string' ? error : error?.code || payload?.code
          if (typeof code === 'string' && /^[a-zA-Z][a-zA-Z0-9_.-]{0,95}$/.test(code)) error_code = code
          if (typeof error?.type === 'string' && /^[a-zA-Z][a-zA-Z0-9_.-]{0,95}$/.test(error.type)) error_type = error.type
        } catch {}
      }
      report({ step: 'login_response', path: url.pathname, status, error_code, error_type })
      if (status < 400 && !reason) return
      reason ||= status === 429 ? 'throttled' : status >= 500 ? 'upstream' : status === 403 ? 'login_forbidden' : 'login_rejected'
      fail(new Error(reason))
    })
    // Attach the rejection handler before navigation so a fast error response
    // is never lost while goto is still waiting for the page.
    failure.catch(() => {})
    report({ step: 'login_start' })
    await Promise.race([page.goto(input.authorize_url, { waitUntil: 'domcontentloaded' }), failure, callback])
    let after = ''
    for (let step = 0; step < 8 && !finished; step++) {
      const result = await Promise.race([
        page.waitForFunction(loginPage, { after }, { polling: 100 }).then(handle => handle.jsonValue()), failure, callback
      ])
      if (result.code) return result
      if (new URL(page.url()).origin !== new URL(input.authorize_url).origin) throw new Error('login_page_changed')
      after = result.key
      report({ step: `login_${result.kind}` })
      const field = selector => page.locator(selector).filter({ visible: true }).first()
      if (result.kind === 'use_password' || result.kind === 'totp_method' || result.kind === 'workspace') {
        const pattern = result.kind === 'use_password' ? /(?:use|continue|log in|sign in)\s+(?:with\s+)?(?:a\s+)?password|(?:使用|通过|改用)密码|密码登录/i : result.kind === 'totp_method' ? /authenticator|身份验证器|验证器应用/i : /personal|个人/i
        const choice = page.locator('a,button').filter({ hasText: pattern, visible: true }).first()
        if (!await choice.count()) throw new Error('workspace_required')
        await Promise.race([choice.click(), failure, callback])
        continue
      }
      if (result.kind === 'email') {
        await field('input[type="email"],input[name="username"],input[name="email"]').fill(input.email)
      } else if (result.kind === 'password') {
        await field('input[type="password"]').fill(input.password)
      } else if (result.kind === 'totp') {
        if (!input.totp_secret) throw new Error('totp_missing')
        const remaining = 30000 - Date.now() % 30000
        if (remaining < 4000) await new Promise(resolve => setTimeout(resolve, remaining + 50))
        const code = totp(input.totp_secret)
        const digits = page.locator('input[maxlength="1"]').filter({ visible: true })
        if (await digits.count() === code.length) {
          for (let i = 0; i < code.length; i++) await digits.nth(i).fill(code[i])
        } else {
          await field('input[autocomplete="one-time-code"],input[name="code"],input[name="totp"],input[inputmode="numeric"]').fill(code)
        }
        // Some segmented inputs submit themselves when the last digit arrives.
        if (finished) return await callback
      } else if (result.kind !== 'consent') {
        throw new Error(result.kind)
      }
      const submit = page.locator('button[type="submit"],input[type="submit"]').filter({ visible: true }).first()
      const button = await submit.count() ? submit : page.getByRole('button', { name: /^(continue|allow|accept|log in|sign in|verify|继续|允许|同意|登录|验证)$/i }).first()
      await Promise.race([button.click(), failure, callback])
    }
    if (finished) return await callback
    throw new Error('login_page_changed')
  } catch (error) {
    report({ step: 'login_diagnostic', path: page ? new URL(page.url()).pathname : '', error_type: error?.name,
      error_code: error?.message?.match(/(?:net::)?ERR_[A-Z_]+|ECONN[A-Z]+/)?.[0] })
    if (error?.name === 'TimeoutError') throw new Error('timeout')
    const known = /^(account_deleted|account_deactivated|password_rejected|totp_rejected|invalid_totp|totp_missing|phone_verification_required|email_verification_required|security_check|region_unsupported|proxy_unreachable|throttled|upstream|login_forbidden|login_rejected|login_runtime|callback_invalid|workspace_required|login_page_changed)$/
    if (known.test(error?.message)) throw error
    throw new Error('network')
  } finally {
    await browser.close()
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  let raw = ''
  for await (const chunk of process.stdin) raw += chunk
  const emit = data => process.stdout.write(`${JSON.stringify(data)}\n`)
  try {
    const result = await completeLogin(JSON.parse(raw), emit)
    emit({ step: 'login_callback', ...result })
  } catch (error) {
    emit({ step: 'login_failed', reason: error.message })
    process.exitCode = 1
  }
}
