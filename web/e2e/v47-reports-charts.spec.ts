import { expect, test } from '@playwright/test'
import { apiPost, createVehicle, login } from './helpers'

// Issue #167: distance over time on the Reports page, as a line and as bars per period.
test('V47: distance chart on the Reports page', async ({ page }) => {
  await login(page)
  const vid = await createVehicle(page.request, 50000, 'Chart test') // initial reading dated today
  const last = new Date().getFullYear() - 1
  await apiPost(page.request, `/vehicles/${String(vid)}/odometer`, { odometer_km: 40000, reading_date: `${String(last)}-03-01`, confirm_decrease: true })
  await apiPost(page.request, `/vehicles/${String(vid)}/odometer`, { odometer_km: 45000, reading_date: `${String(last)}-09-01`, confirm_decrease: true })

  await page.goto('/reports')
  const main = page.getByRole('main')
  await main.getByLabel('Vehicle', { exact: true }).selectOption({ label: 'Mercedes-Benz Chart test' })
  await main.getByLabel('Period').selectOption('all')

  const chart = main.getByRole('group', { name: 'Distance chart' })
  await expect(chart).toBeVisible()
  await expect(main.getByRole('list', { name: 'Legend' })).toContainText('Mercedes-Benz Chart test')
  await expect(chart.locator('circle')).toHaveCount(3)

  // Keyboard: the first reading is announced.
  await chart.focus()
  await page.keyboard.press('ArrowRight')
  await expect(main.getByText('40,000 km', { exact: true })).toBeVisible()

  await main.getByRole('button', { name: 'Per period' }).click()
  await expect(chart.locator('rect[data-bar]').first()).toBeVisible()
  await expect(main.getByLabel('Trend line')).toHaveCount(0)

  // The section folds away and unfolds again, remembering the state across a reload.
  const toggle = main.getByRole('button', { name: 'Distance and operating hours over time' })
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await toggle.click()
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(chart).toHaveCount(0)
  await page.reload()
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await toggle.click()
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await expect(main.getByRole('group', { name: 'Distance chart' })).toBeVisible()
})
