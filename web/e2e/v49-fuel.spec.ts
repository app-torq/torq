import { expect, test, type Page } from '@playwright/test'
import { apiPost, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

async function logFillUp(page: Page, odometer: string, litres: string, price: string) {
  await page.getByRole('button', { name: 'Log fill-up' }).first().click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel(/^Odometer/).fill(odometer)
  await dialog.getByLabel(/^Amount/).fill(litres)
  await dialog.getByLabel(/^Price per/).fill(price)
  await expect(dialog.getByLabel(/Full tank/)).toBeChecked()
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
}

// #184: switch fuel logging on, log two full fill-ups, see the economy, the
// total and the odometer they recorded, then switch it off again.
test('V49: fuel logging', async ({ page }) => {
  await login(page)
  const pref = await page.request.patch('/api/v1/me/preferences', { data: { fuel_economy_unit: 'l_per_100km', distance_unit: 'km', volume_unit: 'l', number_format: 'point' }, headers })
  expect(pref.ok()).toBeTruthy()
  const { vehicle } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'Skoda', model: 'Octavia 35', current_odometer_km: 9000,
  })
  const vid = String(vehicle.id)

  // Off by default: no Fuel tab.
  await page.goto(`/vehicles/${vid}`)
  await expect(page.getByRole('link', { name: 'Fuel', exact: true })).toHaveCount(0)

  // Switch fuel logging on in Edit vehicle.
  await page.getByRole('link', { name: 'Edit', exact: true }).click()
  await page.getByLabel('Fuel logging').check()
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}$`))

  await page.getByRole('link', { name: 'Fuel', exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/fuel$`))

  await logFillUp(page, '10000', '40', '1.80')
  await logFillUp(page, '10500', '35', '1.80')

  // 35 L over 500 km = 7.0 L/100 km; 72.00 + 63.00 = 135.00 spent.
  const list = page.getByRole('region', { name: 'Fill-ups' })
  await expect(list.getByText(/7\.0\s*L\/100 km/).first()).toBeVisible()
  await expect(list.getByText(/63\.00/).first()).toBeVisible()
  const summary = page.getByRole('region', { name: 'Fuel summary' })
  await expect(summary.getByText(/135\.00/)).toBeVisible()

  const res = await page.request.get(`/api/v1/vehicles/${vid}`, { headers })
  const body = (await res.json()) as { vehicle: { current_odometer_km: number } }
  expect(body.vehicle.current_odometer_km).toBe(10500)

  // Switch it off: the tab is gone.
  await page.goto(`/vehicles/${vid}/edit`)
  await page.getByLabel('Fuel logging').uncheck()
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}$`))
  await expect(page.getByRole('link', { name: 'Fuel', exact: true })).toHaveCount(0)
})
