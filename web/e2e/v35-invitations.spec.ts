import { expect, test } from '@playwright/test'
import { createVehicle, login } from './helpers'
import { headers, linkIn, off, smtpSink } from './mail'

interface UserItem { id: number; email: string }

// #61: the administrator invites someone by email; they choose their own
// username and password and see only the vehicle assigned to them. Like V34
// this needs TORQ_BASE_URL and the local test mail server.
test('V35: invitations by email', async ({ page, browser }) => {
  test.skip(!!process.env.TORQ_E2E_URL, 'the container has no TORQ_BASE_URL and cannot reach the test mail server')
  const sink = await smtpSink()
  await login(page)
  let roleId = 0
  let vehicleId = 0
  try {
    const put = await page.request.put('/api/v1/settings/email', {
      data: { ...off, enabled: true, host: '127.0.0.1', port: sink.port, security: 'none', from_address: 'torq@example.test' }, headers,
    })
    expect(put.ok(), await put.text()).toBeTruthy()
    vehicleId = await createVehicle(page.request, 1000, 'V35-Golf')
    const catalog = (await (await page.request.get('/api/v1/roles')).json()) as { permissions: { key: string; scope: string }[] }
    const role = await page.request.post('/api/v1/roles', {
      data: { name: 'V35 Mechanic', all_vehicles: false, permissions: catalog.permissions.filter((p) => p.scope !== 'garage').map((p) => p.key) }, headers,
    })
    expect(role.status(), await role.text()).toBe(201)
    roleId = ((await role.json()) as { role: { id: number } }).role.id

    // Invite through the users page.
    await page.goto('/settings/users')
    await page.getByRole('button', { name: 'Invite user' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Email', { exact: true }).fill('ben@v35.test')
    await dialog.getByLabel('Role', { exact: true }).selectOption({ label: 'V35 Mechanic' })
    await dialog.getByLabel('Mercedes-Benz V35-Golf').selectOption({ label: 'Edit' })
    await dialog.getByRole('button', { name: 'Send invitation' }).click()
    const row = page.getByRole('row').filter({ hasText: 'ben@v35.test' })
    await expect(row.getByText('Invited')).toBeVisible()
    await expect(row.getByText(/Link expires/)).toBeVisible()

    // Ben accepts in another browser and signs in.
    await expect.poll(() => sink.messages.filter((m) => m.includes('To: <ben@v35.test>')).length, { timeout: 15_000 }).toBe(1)
    const link = linkIn(sink.messages, 'ben@v35.test', '/accept-invitation').replace('http://localhost', 'http://127.0.0.1')
    const visitor = await browser.newPage()
    await visitor.goto(link)
    await expect(visitor.getByText(/You were invited to .* with ben@v35.test/)).toBeVisible()
    await visitor.getByLabel('Username').fill('v35-ben')
    await expect(visitor.getByText('Available.')).toBeVisible()
    await visitor.getByLabel('Display name').fill('Ben')
    await visitor.getByLabel('Password', { exact: true }).fill('correct-horse-battery')
    await visitor.getByLabel('Repeat new password').fill('correct-horse-battery')
    await visitor.getByRole('button', { name: 'Set up account' }).click()
    await expect(visitor.getByText('Your account is ready. Sign in with your new password.')).toBeVisible()
    await expect(visitor.getByLabel('Username')).toHaveValue('v35-ben')
    await visitor.getByLabel('Password', { exact: true }).fill('correct-horse-battery')
    await visitor.getByRole('button', { name: 'Sign in', exact: true }).click()
    await expect(visitor.getByRole('heading', { name: 'Dashboard' })).toBeVisible()
    await visitor.goto('/vehicles')
    await expect(visitor.getByRole('link', { name: /V35-Golf/ })).toBeVisible()
    await expect(visitor.getByRole('link', { name: /C 220 CDI/ })).toHaveCount(0)

    // The link worked once.
    await visitor.goto('/')
    await visitor.goto(link)
    await expect(visitor.getByText(/This invitation is no longer valid/)).toBeVisible()
    await visitor.close()

    // A second invitation: resend, then revoke.
    await page.reload()
    await page.getByRole('button', { name: 'Invite user' }).click()
    await page.getByRole('dialog').getByLabel('Email', { exact: true }).fill('carla@v35.test')
    await page.getByRole('dialog').getByRole('button', { name: 'Send invitation' }).click()
    const carla = page.getByRole('row').filter({ hasText: 'carla@v35.test' })
    await carla.getByRole('button', { name: 'Resend' }).click()
    await expect(page.getByText('Invitation sent again to carla@v35.test.')).toBeVisible()
    await carla.getByRole('button', { name: 'Revoke' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Revoke' }).click()
    await expect(carla).toHaveCount(0)
  } finally {
    const users = (await (await page.request.get('/api/v1/users')).json()) as { items: UserItem[] }
    for (const u of users.items.filter((x) => x.email.endsWith('@v35.test'))) {
      await page.request.delete(`/api/v1/users/${u.id}`, { headers })
    }
    if (roleId) await page.request.delete(`/api/v1/roles/${roleId}`, { headers })
    if (vehicleId) await page.request.delete(`/api/v1/vehicles/${vehicleId}`, { headers })
    await page.request.put('/api/v1/settings/email', { data: off, headers })
    sink.server.close()
  }
})
