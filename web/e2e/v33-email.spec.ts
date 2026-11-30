import { expect, test } from '@playwright/test'
import { login } from './helpers'

const headers = { 'X-Torq-Request': '1' }
const off = { enabled: false, host: '', port: 587, security: 'starttls', username: '', password: '', from_address: '', from_name: '' }
const noMail = { email: '', due_soon: false, overdue: false, weekly: false, monthly: false }

// #55: an admin connects a mail server; users add an address and choose the
// reminder emails they get. Nothing is really sent: the server points at a
// closed port, so the test mail reports why it failed.
test('V33: email server and email notifications', async ({ page }) => {
  await login(page)
  try {
    await page.goto('/settings/notifications')
    await expect(page.getByText(/Email isn't set up on this server yet/)).toBeVisible()
    await expect(page.getByLabel('a reminder becomes overdue')).toBeDisabled()

    await page.getByRole('link', { name: 'Email server' }).click()
    await page.getByLabel('SMTP server').fill('127.0.0.1')
    await page.getByLabel('Encryption').selectOption('none')
    await expect(page.getByLabel('Port')).toHaveValue('25')
    await page.getByLabel('Port').fill('1')
    await page.getByLabel(/^Username/).fill('torq')
    await page.getByLabel('Sender address').fill('torq@example.test')
    await page.getByLabel('Send email').check()
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText('Signing in needs SSL/TLS or STARTTLS.')).toBeVisible()
    await page.getByLabel(/^Username/).fill('')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText('Saved', { exact: true })).toBeVisible()

    await page.getByLabel('Recipient').fill('admin@example.test')
    await page.getByRole('button', { name: 'Send test email' }).click()
    await expect(page.getByText(/The mail server can't be reached/).first()).toBeVisible()
    await expect(page.getByRole('cell', { name: 'admin@example.test' })).toBeVisible()

    await page.reload()
    await expect(page.getByLabel('SMTP server')).toHaveValue('127.0.0.1')
    await expect(page.getByLabel('Send email')).toBeChecked()

    await page.getByRole('link', { name: 'Email notifications' }).click()
    await page.getByLabel(/Email address/).fill('admin@example.test')
    await page.getByLabel('a reminder becomes overdue').check()
    await page.getByLabel('weekly: a summary of due reminders').check()
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText('Saved', { exact: true })).toBeVisible()
    await page.reload()
    await expect(page.getByLabel(/Email address/)).toHaveValue('admin@example.test')
    await expect(page.getByLabel('a reminder becomes overdue')).toBeChecked()
    await expect(page.getByLabel('a reminder becomes due soon')).not.toBeChecked()

    // Another account can't use the same address.
    const res = await page.request.post('/api/v1/users', {
      data: { username: 'v33-mail', display_name: 'V33', password: 'correct-horse-battery', role: 'member', email: 'ADMIN@example.test' }, headers,
    })
    expect(res.status()).toBe(409)
    expect((await res.json() as { error: { code: string } }).error.code).toBe('user.email_taken')
  } finally {
    await page.request.put('/api/v1/me/email', { data: noMail, headers })
    await page.request.put('/api/v1/settings/email', { data: off, headers })
  }
})
