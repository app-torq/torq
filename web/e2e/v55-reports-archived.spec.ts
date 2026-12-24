import { expect, test } from '@playwright/test'
import { apiPost, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

// #257: the Reports page covers archived vehicles unless they are switched off.
test('V55: reports with and without archived vehicles', async ({ page }) => {
  await login(page)
  const pref = await page.request.patch('/api/v1/me/preferences', { data: { locale: 'en' }, headers })
  expect(pref.ok()).toBeTruthy()

  const ids: number[] = []
  try {
    for (const model of ['V55 Active', 'V55 Archived']) {
      const { vehicle } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
        make: 'Volvo', model, current_odometer_km: 90000,
      })
      ids.push(vehicle.id)
      await apiPost(page.request, `/vehicles/${String(vehicle.id)}/accessories`, {
        name: 'Roof rack', installed_on: '2025-06-01', part_cost_cents: 12000,
      })
    }
    await apiPost(page.request, `/vehicles/${String(ids[1])}/archive`, {})

    await page.goto('/reports')
    await page.getByLabel('Period', { exact: true }).selectOption({ label: 'All time' })
    const select = page.getByRole('main').getByLabel('Vehicle', { exact: true })
    const activeRow = page.getByRole('row', { name: /Volvo V55 Active/ })
    const archivedRow = page.getByRole('row', { name: /Volvo V55 Archived/ })
    await expect(activeRow).toBeVisible()
    await expect(archivedRow.getByText('Archived', { exact: true })).toBeVisible()
    await expect(select.locator('option', { hasText: 'Volvo V55 Archived (archived)' })).toHaveCount(1)

    const checkbox = page.getByRole('checkbox', { name: 'Include archived vehicles' })
    await expect(checkbox).toBeChecked()
    await checkbox.uncheck()
    await expect(activeRow).toBeVisible()
    await expect(archivedRow).toHaveCount(0)
    await expect(select.locator('option', { hasText: 'V55 Archived' })).toHaveCount(0)
    await expect(select.locator('option', { hasText: 'V55 Active' })).toHaveCount(1)
  } finally {
    for (const id of ids) await page.request.delete(`/api/v1/vehicles/${String(id)}`, { headers })
  }
})
