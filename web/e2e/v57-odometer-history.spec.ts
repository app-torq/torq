import { expect, test } from '@playwright/test'
import { apiPost, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

function daysAgo(n: number): string {
  return new Date(Date.now() - n * 86_400_000).toISOString().slice(0, 10)
}

// #262: a note with every reading, the distance since the reading before, and
// a page with the whole history.
test('V57: odometer history with notes, distances and every reading', async ({ page }) => {
  await login(page)
  const pref = await page.request.patch('/api/v1/me/preferences', { data: { locale: 'en' }, headers })
  expect(pref.ok()).toBeTruthy()

  const created: { id: number; name: string }[] = []
  const create = async (model: string, data: object) => {
    const { vehicle } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', { make: 'Volvo', model, ...data })
    created.push({ id: vehicle.id, name: `Volvo ${model}` })
    return vehicle.id
  }
  try {
    const id = await create('V57 History', { current_odometer_km: 100000, odometer_unit: 'km' })
    await page.setViewportSize({ width: 375, height: 740 })
    await page.goto(`/vehicles/${String(id)}`)
    await page.getByLabel('New odometer reading').fill('100350')
    await page.getByLabel(/Note/).fill('Read before the oil change')
    await page.getByLabel(/Note/).press('Enter')
    const history = page.locator('table').filter({ hasText: 'Manual update' })
    await expect(history.getByText('Read before the oil change')).toBeVisible()
    await expect(history.getByRole('cell', { name: '350 km since the reading before' })).toHaveText('+350 km')
    // The history fits a phone without scrolling sideways.
    const overflow = await history.evaluate((el) => (el.parentElement?.scrollWidth ?? 0) - (el.parentElement?.clientWidth ?? 0))
    expect(overflow).toBeLessThanOrEqual(0)
    await page.setViewportSize({ width: 1280, height: 720 })

    // 53 more readings on two days, through service entries, which carry a date.
    const cats = ((await (await page.request.get('/api/v1/service-categories')).json()) as { items: { id: number }[] }).items
    const category = cats[0]?.id
    for (let i = 0; i < 53; i++) {
      await apiPost(page.request, '/service-logs', {
        vehicle_id: id, service_date: daysAgo(i < 50 ? 200 : 100), odometer_km: 90000 + i * 20, items: [{ category_id: category, cost_cents: 0 }],
      })
    }
    await page.reload()
    await page.getByRole('link', { name: 'Show all readings (55)' }).click()
    await expect(page).toHaveURL(new RegExp(`/vehicles/${String(id)}/readings$`))
    await expect(page.getByRole('heading', { name: 'Odometer readings' })).toBeVisible()
    await expect(page.getByText('55 readings', { exact: true })).toBeVisible()
    await expect(page.getByRole('cell', { name: '90,000 km' })).toHaveCount(0)
    await page.getByRole('button', { name: 'Load more' }).click()
    await expect(page.getByRole('cell', { name: '90,000 km' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Load more' })).toHaveCount(0)

    // Three readings in the period; the oldest counts from the one before it.
    await page.getByLabel('From', { exact: true }).fill(daysAgo(110))
    await page.getByLabel('To', { exact: true }).fill(daysAgo(90))
    await expect(page.getByText('3 readings', { exact: true })).toBeVisible()
    await expect(page.getByRole('row').filter({ hasText: '91,000 km' }).getByRole('cell', { name: '20 km since the reading before' })).toBeVisible()
    await page.getByLabel('To', { exact: true }).fill(daysAgo(105))
    await expect(page.getByText('No readings in this period.')).toBeVisible()

    // 1,000 km and 1,002 km show as 621 mi and 623 mi, so the distance is 2 mi.
    const miles = await create('V57 Miles', { current_odometer_km: 1000, odometer_unit: 'mi' })
    await apiPost(page.request, `/vehicles/${String(miles)}/odometer`, { odometer_km: 1002 })
    await page.goto(`/vehicles/${String(miles)}/readings`)
    await expect(page.getByRole('cell', { name: '621 mi' })).toBeVisible()
    await expect(page.getByRole('row').filter({ hasText: '623 mi' }).getByRole('cell', { name: '2 mi since the reading before' })).toHaveText('+2 mi')
  } finally {
    for (const v of created) await page.request.delete(`/api/v1/vehicles/${String(v.id)}`, { data: { confirm_name: v.name }, headers })
  }
})
