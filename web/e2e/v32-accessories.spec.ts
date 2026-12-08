import { expect, test } from '@playwright/test'
import { apiPost, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }
const pdf = Buffer.from('%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n')

// #56: accessories per vehicle: record one with an invoice, see fitted and
// removed ones with the total and an expired warranty, find them in the cost
// report, the printed history and, when included, on the public link.
test('V32: accessories', async ({ page, browser }) => {
  await login(page)
  const { vehicle } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'Land Rover', model: 'Defender 32', current_odometer_km: 84000,
  })
  const vid = String(vehicle.id)
  await apiPost(page.request, `/vehicles/${vid}/accessories`, {
    name: 'Winter wheels', installed_on: '2025-04-01', removed_on: '2026-02-01', warranty_until: '2026-01-01', part_cost_cents: 80000,
  })

  // Add the tow bar through the form.
  await page.goto(`/vehicles/${vid}/accessories`)
  await page.getByRole('link', { name: 'Add accessory' }).click()
  await page.getByLabel('Name').fill('Anhängerkupplung')
  await page.getByLabel('Manufacturer').fill('Westfalia')
  await page.getByLabel('Part number').fill('305-123')
  await page.getByLabel('Dealer or supplier').fill('Autohaus Nord')
  await page.getByLabel('Purchased on').fill('2026-03-01')
  await page.getByLabel('Fitted on').fill('2026-03-15')
  await page.getByLabel(/Odometer when fitted/).fill('84000')
  await page.getByLabel('Warranty until').fill('2030-03-15')
  await page.getByLabel(/Part cost/).fill('450')
  await page.getByLabel(/Installation cost/).fill('200')
  await page.getByRole('button', { name: 'Save' }).click()

  // The detail page takes the invoice.
  await expect(page.getByRole('heading', { name: 'Anhängerkupplung' })).toBeVisible()
  await page.locator('input[type="file"]').setInputFiles({ name: 'invoice.pdf', mimeType: 'application/pdf', buffer: pdf })
  await expect(page.getByText('invoice.pdf').first()).toBeVisible()

  // The tab: fitted and removed, total of both, expired warranty marked.
  await page.getByRole('main').getByRole('link', { name: 'Accessories' }).click()
  await expect(page.getByTestId('accessories-total')).toContainText('1,450.00')
  await expect(page.getByRole('region', { name: 'Fitted' }).getByText('Anhängerkupplung')).toBeVisible()
  await expect(page.getByRole('region', { name: 'Removed' }).getByText('Warranty ended 2026-01-01')).toBeVisible()

  // #120: the garage-wide list in the main navigation names the vehicle and leads to the accessory.
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name: 'Accessories' }).click()
  await expect(page).toHaveURL(/\/accessories$/)
  await page.getByRole('main').getByLabel('Vehicle').selectOption(vid)
  const towBar = page.getByRole('region', { name: 'Fitted' }).getByRole('link', { name: /Anhängerkupplung/ })
  await expect(towBar).toContainText('Land Rover Defender 32')
  await towBar.click()
  await expect(page.getByRole('heading', { name: 'Anhängerkupplung' })).toBeVisible()

  // Cost report: the accessories' share for 2026 (the wheels were bought in 2025).
  const costs = (await (await page.request.get(`/api/v1/reports/costs?vehicle_id=${vid}&from=2026-01-01&to=2026-12-31`)).json()) as { by_source: Record<string, number> }
  expect(costs.by_source.accessories_cents).toBe(65000)

  // Printed history.
  await page.goto(`/vehicles/${vid}/history/print`)
  await expect(page.getByRole('heading', { name: 'Accessories' })).toBeVisible()
  await expect(page.getByText(/Anhängerkupplung · Westfalia · 305-123/)).toBeVisible()

  // Public link with accessories: no money, no dealer.
  const share = await page.request.put(`/api/v1/vehicles/${vid}/share`, { data: { include_accessories: true }, headers })
  expect(share.ok()).toBeTruthy()
  const { share: link } = (await share.json()) as { share: { path: string } }
  const visitor = await browser.newContext({ locale: 'en-US' })
  const guest = await visitor.newPage()
  await guest.goto(link.path)
  await expect(guest.getByRole('heading', { name: 'Accessories' })).toBeVisible()
  await expect(guest.getByText(/Anhängerkupplung · Westfalia · 305-123/)).toBeVisible()
  for (const hidden of ['Autohaus Nord', '650.00', '450.00']) {
    await expect(guest.getByText(hidden)).toHaveCount(0)
  }
  await visitor.close()
  await page.request.delete(`/api/v1/vehicles/${vid}/share`, { headers })
})
