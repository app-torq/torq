import { expect, test } from '@playwright/test'
import { login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

// #59: an admin turns on links to the legal notice and privacy policy; they
// show in the footer, on the sign-in page and on public vehicle pages.
test('V31: legal notice and privacy links', async ({ page }) => {
  await login(page)
  try {
    await page.goto('/settings/instance')
    const card = page.locator('section', { hasText: 'Legal notice and privacy' })
    await card.getByLabel('Show the links').check()
    await card.getByLabel(/^Legal notice/).fill('garage.example/impressum')
    await card.getByRole('button', { name: 'Save' }).click()
    await expect(card.getByText('Enter a full http(s) address.')).toBeVisible()

    await card.getByLabel(/^Legal notice/).fill('https://garage.example/impressum')
    await card.getByLabel(/^Privacy policy/).fill('https://garage.example/datenschutz')
    await card.getByRole('button', { name: 'Add link' }).click()
    await card.getByLabel('Label').fill('Contact')
    await card.getByLabel('Address').fill('https://garage.example/contact')
    await card.getByRole('button', { name: 'Save' }).click()
    await expect(card.getByText('Saved')).toBeVisible()

    // The footer of every signed-in page.
    const footer = page.getByRole('navigation', { name: 'Legal' })
    await expect(footer.getByRole('link', { name: 'Legal notice' })).toHaveAttribute('href', 'https://garage.example/impressum')
    await expect(footer.getByRole('link', { name: 'Contact' })).toHaveAttribute('target', '_blank')
    await page.goto('/vehicles')
    await expect(footer.getByRole('link', { name: 'Privacy policy' })).toBeVisible()

    // A public vehicle link that doesn't exist still shows them.
    await page.goto('/s/does-not-exist')
    await expect(page.getByRole('link', { name: 'Privacy policy' })).toBeVisible()

    // Signed out: below the sign-in form.
    await page.context().clearCookies()
    await page.goto('/')
    await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeVisible()
    await expect(page.getByRole('link', { name: 'Legal notice' })).toBeVisible()
    await expect(page.getByRole('link', { name: 'Contact' })).toBeVisible()
  } finally {
    await login(page)
    await page.request.patch('/api/v1/settings/instance', { data: { legal: { enabled: false } }, headers })
  }
  await page.goto('/')
  await expect(page.getByRole('navigation', { name: 'Legal' })).toHaveCount(0)
})
