import { expect, test } from '@playwright/test'
import { ADMIN, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

// Quickstart V5 (specs/003-mobile-client-api): an app sign-in shows up under
// Settings → Devices and can be signed out from the browser.
test('V17: devices list shows an app sign-in and signs it out', async ({ page, request }) => {
  const res = await request.post('/api/v1/auth/login', {
    data: { username: ADMIN.username, password: ADMIN.password, token: true, device_name: 'E2E Phone' }, headers,
  })
  expect(res.ok()).toBeTruthy()
  const { token } = (await res.json()) as { token: string }
  const asApp = { Authorization: `Bearer ${token}` }
  expect((await request.get('/api/v1/auth/me', { headers: asApp })).status()).toBe(200)

  await login(page)
  await page.goto('/settings/devices')
  await expect(page.getByRole('heading', { name: 'Devices' })).toBeVisible()
  await expect(page.getByRole('row', { name: /This device/ })).toBeVisible()
  const phone = page.getByRole('row', { name: /E2E Phone/ })
  await expect(phone).toBeVisible()

  await phone.getByRole('button', { name: 'Sign out' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Sign out' }).click()
  await expect(phone).toHaveCount(0)
  expect((await request.get('/api/v1/auth/me', { headers: asApp })).status()).toBe(401)

  // Browser sessions are named by browser and system, translated.
  await page.request.patch('/api/v1/me/preferences', { data: { locale: 'de' }, headers })
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Geräte' })).toBeVisible()
  await expect(page.getByRole('row', { name: /Dieses Gerät/ })).toContainText(/Chrome unter (macOS|Linux|Windows)/)
  await page.request.patch('/api/v1/me/preferences', { data: { locale: 'en' }, headers })
})

// Issue #128: the app pairs by scanning the QR code shown under Settings → Devices.
test('V17: pairing the app by QR code adds it to the device list', async ({ page }) => {
  await login(page)
  await page.goto('/settings/devices')
  const minted = page.waitForResponse((r) => r.url().endsWith('/api/v1/me/device-link') && r.request().method() === 'POST')
  await page.getByRole('button', { name: 'Pair mobile app' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('img', { name: 'QR code to sign in the torq app' })).toBeVisible()
  const { code, url } = (await (await minted).json()) as { code: string; url: string }
  expect(url).toContain(`code=${code}`)
  await expect(dialog).toContainText(/Valid for [12]:\d\d/)

  // The app claims the code without a session, as the scan would.
  const claim = await page.request.post('/api/v1/auth/device-link/claim', { data: { code, device_name: 'E2E phone' }, headers })
  expect(claim.ok()).toBeTruthy()
  const { token } = (await claim.json()) as { token: string }
  expect(token).toBeTruthy()
  // Single use and the other refusals are covered by the Go tests; a refused
  // claim here would count against the sign-in throttle the other specs share.

  await dialog.getByRole('button', { name: 'Done' }).click()
  const phone = page.getByRole('row', { name: /E2E phone/ })
  await expect(phone).toBeVisible()

  // Sign it out again so later specs see a clean list.
  await phone.getByRole('button', { name: 'Sign out' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Sign out' }).click()
  await expect(phone).toHaveCount(0)
})
