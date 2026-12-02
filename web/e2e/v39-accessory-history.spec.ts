import { expect, test } from '@playwright/test'
import { apiPost, createVehicle, login } from './helpers'

// Issue #79: fitting and removing an accessory show up in the history; what
// was received back counts against the cost.
test('V39: accessories in the history with the amount received back', async ({ page }) => {
  await login(page)
  const id = await createVehicle(page.request, 80000, 'Accessory history')
  const { accessory } = await apiPost<{ accessory: { id: number } }>(page.request, `/vehicles/${String(id)}/accessories`, {
    name: 'Roof rack', installed_on: '2026-03-01', part_cost_cents: 30000, installation_cost_cents: 2000,
  })

  // Remove it in the form, with the reading and the amount received back.
  await page.goto(`/vehicles/${String(id)}/accessories/${String(accessory.id)}/edit`)
  await expect(page.getByLabel(/Amount received back/)).toHaveCount(0)
  await page.getByLabel(/Removed on/).fill('2026-10-01')
  await page.getByLabel(/Odometer when removed/).fill('91000')
  await page.getByLabel(/Amount received back/).fill('150')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Reading when removed')).toBeVisible()

  // The history lists the fitting and the removal.
  await page.goto(`/vehicles/${String(id)}/history`)
  const removed = page.getByRole('link').filter({ hasText: 'Accessory removed' })
  await expect(removed).toContainText('Roof rack')
  await expect(removed).toContainText('91,000 km')
  await expect(removed).toContainText(/received back €150\.00/)
  await expect(removed).not.toContainText(/[-−]€/)
  const fitted = page.getByRole('link').filter({ hasText: 'Accessory fitted' })
  await expect(fitted).toContainText('320.00')
  await removed.click()
  await expect(page).toHaveURL(new RegExp(`/accessories/${String(accessory.id)}$`))

  // The cost report counts what was received back.
  const res = await page.request.get(`/api/v1/reports/costs?vehicle_id=${String(id)}&from=2026-01-01&to=2026-12-31`)
  const report = (await res.json()) as { total_cents: number; accessory_refunds_cents: number }
  expect(report.total_cents).toBe(17000)
  expect(report.accessory_refunds_cents).toBe(15000)
})
