import { createServer, type Server } from 'node:net'
import { expect, test } from '@playwright/test'
import { login } from './helpers'

const headers = { 'X-Torq-Request': '1' }
const off = { enabled: false, host: '', port: 587, security: 'starttls', username: '', password: '', from_address: '', from_name: '' }

/** A minimal SMTP server that keeps every message it receives. */
async function smtpSink(): Promise<{ server: Server; port: number; messages: string[] }> {
  const messages: string[] = []
  const server = createServer((socket) => {
    let buf = ''
    let data = false
    socket.write('220 sink ESMTP\r\n')
    socket.on('data', (chunk) => {
      buf += chunk.toString('latin1')
      for (;;) {
        if (data) {
          const end = buf.indexOf('\r\n.\r\n')
          if (end < 0) return
          messages.push(buf.slice(0, end))
          buf = buf.slice(end + 5)
          data = false
          socket.write('250 OK\r\n')
          continue
        }
        const nl = buf.indexOf('\r\n')
        if (nl < 0) return
        const line = buf.slice(0, nl).toUpperCase()
        buf = buf.slice(nl + 2)
        if (line.startsWith('EHLO') || line.startsWith('HELO')) socket.write('250-sink\r\n250 8BITMIME\r\n')
        else if (line === 'DATA') {
          data = true
          socket.write('354 go ahead\r\n')
        } else if (line === 'QUIT') socket.end('221 bye\r\n')
        else socket.write('250 OK\r\n')
      }
    })
  })
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
  const address = server.address()
  return { server, port: typeof address === 'object' && address ? address.port : 0, messages }
}

/** Decodes the quoted-printable bodies enough to read a link. */
function qpDecode(s: string): string {
  return s.replace(/=\r\n/g, '').replace(/=([0-9A-F]{2})/g, (_, h: string) => String.fromCharCode(parseInt(h, 16)))
}

function linkIn(messages: string[], to: string, path: string): string {
  const msg = [...messages].reverse().find((m) => m.includes(`To: <${to}>`))
  const match = msg && new RegExp(`(https?://[^\\s"<>]+${path}#[A-Za-z0-9_-]+)`).exec(qpDecode(msg))
  if (!match?.[1]) throw new Error(`no ${path} link to ${to}`)
  return match[1]
}

// #60: a member who forgot their password requests a link and chooses a new
// one. The server needs TORQ_BASE_URL and must reach the sink, so this runs
// against the locally started server only.
test('V34: password reset by email', async ({ page, browser }) => {
  test.skip(!!process.env.TORQ_E2E_URL, 'the container has no TORQ_BASE_URL and cannot reach the test mail server')
  const sink = await smtpSink()
  await login(page)
  let userId = 0
  try {
    const put = await page.request.put('/api/v1/settings/email', {
      data: { ...off, enabled: true, host: '127.0.0.1', port: sink.port, security: 'none', from_address: 'torq@example.test' }, headers,
    })
    expect(put.ok(), await put.text()).toBeTruthy()
    // An address set by the administrator counts as confirmed.
    const res = await page.request.post('/api/v1/users', {
      data: { username: 'v34-lena', display_name: 'Lena', password: 'correct-horse-battery', role: 'member', email: 'lena@example.test' }, headers,
    })
    expect(res.status()).toBe(201)
    userId = ((await res.json()) as { user: { id: number } }).user.id

    const visitor = await browser.newPage()
    await visitor.goto('/')
    await visitor.getByRole('link', { name: 'Forgot password?' }).click()
    await visitor.getByLabel('Username or email address').fill('LENA@example.test')
    await visitor.getByRole('button', { name: 'Send link' }).click()
    await expect(visitor.getByText(/If an account with a confirmed email address matches/)).toBeVisible()

    await expect.poll(() => sink.messages.filter((m) => m.includes('To: <lena@example.test>')).length, { timeout: 15_000 }).toBe(1)
    const link = linkIn(sink.messages, 'lena@example.test', '/reset-password')
    await visitor.goto(link.replace('http://localhost', 'http://127.0.0.1'))
    await expect(visitor).toHaveURL(/\/reset-password$/)
    await visitor.getByLabel('New password', { exact: true }).fill('a-brand-new-password')
    await visitor.getByLabel('Repeat new password').fill('a-brand-new-password')
    await visitor.getByRole('button', { name: 'Set new password' }).click()
    await expect(visitor.getByText(/Your password was changed/)).toBeVisible()

    // The link works once; the new password signs in. (A link that differs
    // only in its fragment wouldn't reload the page, so leave it first.)
    await visitor.goto('/forgot-password')
    await visitor.goto(link.replace('http://localhost', 'http://127.0.0.1'))
    await visitor.getByLabel('New password', { exact: true }).fill('a-brand-new-password')
    await visitor.getByLabel('Repeat new password').fill('a-brand-new-password')
    await visitor.getByRole('button', { name: 'Set new password' }).click()
    await expect(visitor.getByText(/This link is no longer valid/)).toBeVisible()
    await visitor.getByRole('link', { name: 'Request a new link' }).click()
    await visitor.getByRole('link', { name: 'Back to sign-in' }).click()
    await visitor.getByLabel('Username').fill('v34-lena')
    await visitor.getByLabel('Password', { exact: true }).fill('a-brand-new-password')
    await visitor.getByRole('button', { name: 'Sign in', exact: true }).click()
    await expect(visitor.getByRole('heading', { name: 'Dashboard' })).toBeVisible()

    // Lena changes her address: it needs confirming before it counts.
    await visitor.goto('/settings/notifications')
    await visitor.getByLabel(/Email address/).fill('lena@new.test')
    await visitor.getByRole('button', { name: 'Save' }).click()
    await expect(visitor.getByText('Not confirmed')).toBeVisible()
    await expect.poll(() => sink.messages.filter((m) => m.includes('To: <lena@new.test>')).length, { timeout: 15_000 }).toBe(1)
    await visitor.goto(linkIn(sink.messages, 'lena@new.test', '/confirm-email').replace('http://localhost', 'http://127.0.0.1'))
    await visitor.getByRole('button', { name: 'Confirm address' }).click()
    await expect(visitor.getByText('Your email address is confirmed.')).toBeVisible()
    await visitor.goto('/settings/notifications')
    await expect(visitor.getByText('Confirmed', { exact: true })).toBeVisible()
    await visitor.close()
  } finally {
    if (userId) await page.request.delete(`/api/v1/users/${userId}`, { headers })
    await page.request.put('/api/v1/settings/email', { data: off, headers })
    sink.server.close()
  }
})
