import { after, before, test } from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { completeLogin, totp, loginError } from './login.mjs'

let server, base
const received = []
const form = (action, input) => `<form method="post" action="${action}">${input}<button type="submit">Continue</button></form>`
before(async () => {
  server = createServer(async (req, res) => {
    const url = new URL(req.url, 'http://localhost')
    let body = ''
    for await (const chunk of req) body += chunk
    const query = url.search
    const mode = url.searchParams.get('mode') || 'normal'
    res.setHeader('Content-Type', 'text/html')
    if (req.method === 'POST') received.push({ path: url.pathname, mode, body: new URLSearchParams(body) })
    if (url.pathname === '/authorize' || url.pathname === '/log-in') {
      if (mode === 'region' || mode === 'forbidden') {
        res.writeHead(403, { 'Content-Type': 'application/json' })
        return res.end(JSON.stringify({ error: { code: mode === 'region' ? 'unsupported_country_region_territory' : 'request_forbidden', type: 'request_forbidden' } }))
      }
      if (mode === 'challenge_header') {
        res.setHeader('cf-mitigated', 'challenge')
        return res.end('<p>Please wait</p>')
      }
      return res.end(form('/api/accounts/identify' + query, '<input type="email" name="email">'))
    }
    if (url.pathname === '/api/accounts/identify') {
      // Exercise a delayed server response without any fixed sleep in the client.
      if (mode === 'slow') await new Promise(resolve => setTimeout(resolve, 220))
      res.writeHead(303, { Location: (['methods', 'use_password'].includes(mode) ? '/email-verification' : '/log-in/password') + query })
      return res.end()
    }
    if (url.pathname === '/log-in/password') return res.end(form('/api/accounts/password' + query, '<input type="password" name="password">'))
    if (url.pathname === '/api/accounts/password') {
      if (['deleted', 'deactivated', 'email_code', 'phone_code', 'bad_password'].includes(mode)) {
        res.writeHead(400, { 'Content-Type': 'application/json' })
        const code = { deleted: 'account_deleted', deactivated: 'account_deactivated', email_code: 'email_verification_required', phone_code: 'phone_verification_required', bad_password: 'incorrect_password' }[mode]
        return res.end(JSON.stringify({ error: { code } }))
      }
      const next = mode === 'phone' ? '/add-phone' : mode === 'captcha' ? '/challenge' : mode === 'email' ? '/email-verification' : mode === 'methods' ? '/mfa-select' : mode === 'password_only' ? '/oauth/consent' : '/mfa'
      res.writeHead(303, { Location: next + query })
      return res.end()
    }
    if (url.pathname === '/mfa') return res.end(form('/api/accounts/mfa/verify' + query, mode === 'segmented' ?
      Array.from({ length: 6 }, (_, i) => `<input maxlength="1" name="digit${i}" required>`).join('') : '<input autocomplete="one-time-code" name="code">'))
    if (url.pathname === '/mfa-select') return res.end(`<a href="/mfa${query}">Authenticator app</a>`)
    if (url.pathname === '/api/accounts/mfa/verify') {
      res.writeHead(303, { Location: (mode === 'methods' ? '/workspace' : '/oauth/consent') + query })
      return res.end()
    }
    if (url.pathname === '/workspace') return res.end(`<a href="/oauth/consent${query}">Personal</a>`)
    if (url.pathname === '/oauth/consent') return res.end(form('/finish' + query, '<p>Allow access</p>'))
    if (url.pathname === '/finish') {
      res.writeHead(303, { Location: `http://localhost:1455/auth/callback?code=sample-code&state=${mode === 'bad_state' ? 'different' : 'sample-state'}` })
      return res.end()
    }
    if (url.pathname === '/add-phone') return res.end('<input type="tel"><p>Verify phone</p>')
    if (url.pathname === '/challenge') return res.end('<p>Verify you are human</p>')
    if (url.pathname === '/email-verification') return res.end(['methods', 'use_password'].includes(mode) ?
      `<a href="/log-in/password${query}">${mode === 'methods' ? 'Continue with password' : 'Use password'}</a>` : '<input autocomplete="one-time-code"><p>Email verification</p>')
    res.end('<p>Loading</p>')
  })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  base = `http://127.0.0.1:${server.address().port}`
})
after(async () => { server.closeAllConnections(); await new Promise(resolve => server.close(resolve)) })

const input = mode => ({
  email: 'demo@example.invalid', password: 'sample-password', totp_secret: 'GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ',
  authorize_url: `${base}/authorize?state=sample-state&mode=${mode}`, redirect_uri: 'http://localhost:1455/auth/callback'
})
const options = { launch: process.platform === 'win32' ? { channel: 'msedge' } : {}, timeout: 10000 }

test('TOTP follows the RFC 6238 SHA-1 vectors with six digits', () => {
  const secret = 'GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ'
  for (const [seconds, code] of [[59, '287082'], [1111111109, '081804'], [1111111111, '050471'], [1234567890, '005924'], [2000000000, '279037'], [20000000000, '353130']]) {
    assert.equal(totp(secret, seconds * 1000), code)
  }
  assert.throws(() => totp('bad!secret'), /invalid_totp/)
})
test('only an explicit provider code identifies a deleted account', () => {
  assert.equal(loginError({ error: { code: 'account_deleted' } }), 'account_deleted')
  assert.equal(loginError({ error: { message: 'account deleted or deactivated' } }), undefined)
  assert.equal(loginError({ error: { code: 'account_deactivated' } }), 'account_deactivated')
  assert.equal(loginError({ error: { code: 'email_verification_required' } }), 'email_verification_required')
  assert.equal(loginError({ error: { code: 'phone_verification_required' } }), 'phone_verification_required')
})
test('email, password, fresh TOTP and consent finish in the background', async () => {
  const steps = []
  const result = await completeLogin(input('slow'), e => steps.push(e), options)
  assert.deepEqual(result, { code: 'sample-code', state: 'sample-state' })
  assert.ok(steps.some(e => e.step === 'login_totp'))
  assert.equal(received.find(e => e.mode === 'slow' && e.path === '/api/accounts/password').body.get('password'), 'sample-password')
  assert.match(received.find(e => e.mode === 'slow' && e.path === '/api/accounts/mfa/verify').body.get('code'), /^\d{6}$/)
  assert.ok(!JSON.stringify(steps).includes('sample-password'))
})
test('chooses password login and an authenticator when alternatives are offered', async () => {
  const steps = []
  assert.deepEqual(await completeLogin(input('methods'), e => steps.push(e.step), options), { code: 'sample-code', state: 'sample-state' })
  assert.ok(steps.includes('login_use_password'))
  assert.ok(steps.includes('login_totp_method'))
  assert.ok(steps.includes('login_workspace'))
})
test('password-only accounts finish without requesting a TOTP secret', async () => {
  const params = { ...input('password_only'), totp_secret: '' }
  const steps = []
  assert.deepEqual(await completeLogin(params, e => steps.push(e.step), options), { code: 'sample-code', state: 'sample-state' })
  assert.ok(!steps.includes('login_totp'))
})
test('also recognizes the short Use password link', async () => {
  assert.deepEqual(await completeLogin(input('use_password'), () => {}, options), { code: 'sample-code', state: 'sample-state' })
})
test('fills all six visible TOTP boxes', async () => {
  assert.deepEqual(await completeLogin(input('segmented'), () => {}, options), { code: 'sample-code', state: 'sample-state' })
  const values = received.find(e => e.mode === 'segmented' && e.path === '/api/accounts/mfa/verify').body
  for (let i = 0; i < 6; i++) assert.match(values.get('digit' + i), /^\d$/)
})
test('an explicit challenge response stops before submitting credentials', async () => {
  await assert.rejects(completeLogin(input('challenge_header'), () => {}, options), /^Error: security_check$/)
  assert.equal(received.filter(e => e.mode === 'challenge_header').length, 0)
})
test('an unsupported login region is reported with the provider code before submitting credentials', async () => {
  const steps = []
  await assert.rejects(completeLogin(input('region'), event => steps.push(event), options), /^Error: region_unsupported$/)
  assert.ok(steps.some(event => event.step === 'login_response' && event.status === 403 &&
    event.error_code === 'unsupported_country_region_territory' && event.error_type === 'request_forbidden'))
  assert.equal(received.filter(event => event.mode === 'region').length, 0)
})
test('a plain 403 is distinguished from a security verification page', async () => {
  await assert.rejects(completeLogin(input('forbidden'), () => {}, options), /^Error: login_forbidden$/)
  assert.equal(received.filter(event => event.mode === 'forbidden').length, 0)
})
test('an unreachable proxy is identified without submitting credentials', async () => {
  await assert.rejects(completeLogin({ ...input('proxy'), proxy_url: 'http://127.0.0.1:1' }, () => {}, options), /^Error: proxy_unreachable$/)
  assert.equal(received.filter(event => event.mode === 'proxy').length, 0)
})
for (const [mode, reason] of [['phone', 'phone_verification_required'], ['captcha', 'security_check'], ['email', 'email_verification_required'], ['email_code', 'email_verification_required'], ['phone_code', 'phone_verification_required'], ['bad_password', 'password_rejected'], ['deleted', 'account_deleted'], ['deactivated', 'account_deactivated'], ['bad_state', 'callback_invalid']]) {
  test(`stops once for ${mode}`, async () => {
    await assert.rejects(completeLogin(input(mode), () => {}, options), new RegExp(`^Error: ${reason}$`))
    assert.equal(received.filter(e => e.mode === mode && e.path === '/api/accounts/password').length, 1)
  })
}
test('an unknown page times out and releases its browser', async () => {
  const params = input('unknown')
  params.authorize_url = `${base}/unknown?state=sample-state`
  await assert.rejects(completeLogin(params, () => {}, { ...options, timeout: 500 }), /^Error: timeout$/)
})
