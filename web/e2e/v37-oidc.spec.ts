import { expect, test, type Browser, type Page } from '@playwright/test'
import { ADMIN } from './helpers'

const headers = { 'X-Torq-Request': '1' }

// Single sign-on (#46) against the fake provider in oidc-provider.mjs, which
// playwright.config.ts starts next to the server. The provider sends the
// browser back to TORQ_BASE_URL, so these pages use localhost like v28.
test('V37: single sign-on', async ({ page, browser, baseURL }) => {
  test.skip(!!process.env.TORQ_E2E_URL, 'the container run has no single sign-on provider')
  const info = (await (await page.request.get('/api/v1/instance')).json()) as { oidc: { label: string } | null }
  expect(info.oidc?.label).toBe('Test ID')
  const origin = (baseURL ?? '').replace('127.0.0.1', 'localhost')

  const newPage = async (b: Browser) => (await b.newContext({ locale: 'en-US', baseURL: origin })).newPage()
  const atProvider = async (p: Page, username: string) => {
    await expect(p.getByRole('heading', { name: 'Test ID' })).toBeVisible()
    await p.getByLabel('Username').fill(username)
    await p.getByRole('button', { name: 'Approve' }).click()
  }

  // The administrator links their account from the security settings.
  const admin = await newPage(browser)
  const res = await admin.request.post('/api/v1/auth/login', { data: { username: ADMIN.username, password: ADMIN.password }, headers })
  expect(res.ok()).toBeTruthy()
  try {
    await admin.goto('/settings/security')
    await admin.getByRole('button', { name: 'Link Test ID' }).click()
    await atProvider(admin, 'v37-marek')
    await expect(admin.getByText('Your account is now linked with Test ID.')).toBeVisible()
    await expect(admin.getByText('Linked with Test ID as v37-marek@id.test')).toBeVisible()

    // A fresh browser signs in with the provider and lands in the garage.
    const visitor = await newPage(browser)
    await visitor.goto('/')
    await visitor.getByRole('button', { name: 'Sign in with Test ID' }).click()
    await atProvider(visitor, 'v37-marek')
    await expect(visitor.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
    const me = (await (await visitor.request.get('/api/v1/auth/me')).json()) as { user: { username: string } }
    expect(me.user.username).toBe(ADMIN.username)
    await visitor.goto('/settings/devices')
    await expect(visitor.getByText('via single sign-on')).toBeVisible()
    await visitor.context().close()

    // Someone without an account gets one (TORQ_OIDC_AUTO_CREATE=true).
    const newcomer = await newPage(browser)
    await newcomer.goto('/')
    await newcomer.getByRole('button', { name: 'Sign in with Test ID' }).click()
    await atProvider(newcomer, 'v37-new')
    await expect(newcomer.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
    const created = (await (await newcomer.request.get('/api/v1/auth/me')).json()) as { user: { username: string; role_builtin_key: string; has_password: boolean } }
    expect(created.user).toMatchObject({ username: 'v37-new', role_builtin_key: 'member', has_password: false })
    await newcomer.context().close()

    // Cancelling at the provider returns to the sign-in page.
    const canceller = await newPage(browser)
    await canceller.goto('/')
    await canceller.getByRole('button', { name: 'Sign in with Test ID' }).click()
    await canceller.getByRole('button', { name: 'Deny' }).click()
    await expect(canceller.getByText('Sign-in was cancelled.')).toBeVisible()
    await canceller.context().close()

    // The administrator sees the link in the user list and unlinks their own.
    await admin.goto('/settings/users')
    await expect(admin.getByRole('row', { name: /v37-new/ }).getByText('SSO')).toBeVisible()
    await admin.goto('/settings/security')
    await admin.getByRole('button', { name: 'Unlink' }).click()
    await admin.getByRole('dialog').getByRole('button', { name: 'Unlink' }).click()
    await expect(admin.getByRole('button', { name: 'Link Test ID' })).toBeVisible()
  } finally {
    const users = (await (await admin.request.get('/api/v1/users')).json()) as { items: { id: number; username: string }[] }
    for (const u of users.items.filter((x) => x.username.startsWith('v37-'))) {
      await admin.request.delete(`/api/v1/users/${u.id}`, { headers })
    }
    await admin.request.delete('/api/v1/me/oidc', { headers })
    await admin.context().close()
  }
})
