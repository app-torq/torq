import { expect, test } from '@playwright/test'
import { apiPost, login } from './helpers'

const pdf = Buffer.from('%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n')

// #104: tyre and wheel sets per vehicle: add summer and winter sets, see the
// DOT age caution, swap sets to track distance driven and swap history, log
// low winter tread depth, and see the swap events in vehicle history.
// #146: tyres and wheels cost, an invoice on the set, and a swap linked to
// the service entry that holds the fitting cost.
// #214: a mixed setup with one set on each axle.
// #236: the vehicle's spare wheel.
test('V46: tyre and wheel sets', async ({ page }) => {
  await login(page)
  const { vehicle } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'Volkswagen', model: 'Golf 46', current_odometer_km: 50000,
  })
  const vid = String(vehicle.id)

  // Open the vehicle's Tyres tab.
  await page.goto(`/vehicles/${vid}`)
  await page.getByRole('link', { name: 'Tyres', exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/tyres$`))

  // Add a Summer set.
  await page.getByRole('link', { name: 'Add tyre set' }).click()
  await page.getByLabel('Name').fill('Summer Alloys')
  await page.getByLabel('Season').selectOption('summer')
  await page.getByLabel(/Brand/).fill('Michelin')
  await page.getByLabel(/Model/).fill('Pilot Sport 5')
  await page.getByLabel(/^Size\b/).fill('225/45 R17')
  await page.getByLabel('DOT code').fill('2022')
  await page.getByLabel('Storage location').fill('Garage rack')
  await page.getByLabel(/Tyres cost/).fill('640')
  await page.getByLabel(/Wheels \/ rims cost/).fill('480')
  await page.getByRole('button', { name: 'Save' }).click()

  await expect(page.getByRole('heading', { name: 'Summer Alloys' })).toBeVisible()
  await expect(page.getByText('640.00').first()).toBeVisible()
  await expect(page.getByText('480.00').first()).toBeVisible()
  await expect(page.getByText('1,120.00').first()).toBeVisible()
  await page.locator('input[type="file"]').setInputFiles({ name: 'tyre-invoice.pdf', mimeType: 'application/pdf', buffer: pdf })
  await expect(page.getByText('tyre-invoice.pdf').first()).toBeVisible()
  await page.getByRole('link', { name: 'Tyres', exact: true }).click()

  const active = page.getByRole('region', { name: 'Active' })
  const summerCard = active.getByRole('listitem').filter({ hasText: 'Summer Alloys' })
  await expect(summerCard).toBeVisible()
  await expect(summerCard).toContainText('Summer')
  await expect(summerCard).toContainText('Stored')
  await expect(summerCard).toContainText('Michelin Pilot Sport 5')
  await expect(summerCard).toContainText('225/45 R17')
  await expect(summerCard).toContainText('DOT 2022')
  await expect(summerCard).toContainText('Garage rack')

  // Add a Winter set with a 2019 DOT and verify the age/caution indicator.
  await page.getByRole('link', { name: 'Add tyre set' }).click()
  await page.getByLabel('Name').fill('Winter Steels')
  await page.getByLabel('Season').selectOption('winter')
  await page.getByLabel(/^Size\b/).fill('205/55 R16')
  await page.getByLabel('DOT code').fill('4019')
  await page.getByLabel('Storage location').fill('Basement')
  await page.getByRole('button', { name: 'Save' }).click()

  await expect(page.getByRole('heading', { name: 'Winter Steels' })).toBeVisible()
  await page.getByRole('link', { name: 'Tyres', exact: true }).click()

  await expect(summerCard).toBeVisible()
  const winterCard = active.getByRole('listitem').filter({ hasText: 'Winter Steels' })
  await expect(winterCard).toBeVisible()
  await expect(winterCard).toContainText('Winter')
  await expect(winterCard).toContainText('205/55 R16')
  await expect(winterCard).toContainText('DOT 4019')
  await expect(winterCard).toContainText('Ageing (6+ yrs)')
  await expect(winterCard).toContainText('Basement')

  // Mount Summer Alloys at 50,000 km, then mount Winter Steels at 58,000 km.
  const dialog = page.getByRole('dialog')
  await summerCard.getByRole('button', { name: 'Mount set' }).click()
  await expect(dialog).toBeVisible()
  await dialog.getByLabel(/Odometer/).fill('50000')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await expect(summerCard).toContainText('Mounted')

  // The fitting is a service entry of its own; the swap links to it (#146).
  const { service_log: fitting } = await apiPost<{ service_log: { id: number } }>(page.request, '/service-logs', {
    vehicle_id: vehicle.id, service_date: new Date().toISOString().slice(0, 10), odometer_km: 58000, items: [{ category_id: 1, cost_cents: 6000 }],
  })
  // The entry was written behind the app's back, so drop its cached (empty) service entry list.
  await page.reload()
  await winterCard.getByRole('button', { name: 'Mount set' }).click()
  await expect(dialog).toBeVisible()
  await dialog.getByLabel(/Odometer/).fill('58000')
  await dialog.getByLabel('Service entry').selectOption(String(fitting.id))
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()

  await expect(winterCard).toContainText('Mounted')
  await expect(summerCard).toContainText('Stored')
  await expect(summerCard).toContainText('8,000 km driven')

  const swapHistory = page.getByRole('region', { name: 'Swap history' })
  await expect(swapHistory.getByRole('listitem')).toHaveCount(2)
  await expect(swapHistory.getByRole('listitem').filter({ hasText: '50,000 km' })).toContainText('Mounted: Summer Alloys')
  const secondSwap = swapHistory.getByRole('listitem').filter({ hasText: '58,000 km' })
  await expect(secondSwap).toContainText('Mounted: Winter Steels')
  await expect(secondSwap).toContainText('Unmounted: Summer Alloys')
  await expect(secondSwap.getByRole('link', { name: 'Service entry' })).toHaveAttribute('href', `/service/${String(fitting.id)}`)

  // Log a tread depth measurement on Winter Steels and verify low-tread indicator (< 4.0 mm).
  await winterCard.getByRole('button', { name: 'Log measurement' }).click()
  await expect(dialog).toBeVisible()
  await dialog.getByLabel('Front left').fill('3.2')
  await dialog.getByLabel('Front right').fill('3.3')
  await dialog.getByLabel('Rear left').fill('3.8')
  await dialog.getByLabel('Rear right').fill('3.7')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()

  await expect(winterCard).toContainText('Min 3.2 mm')
  await expect(winterCard).toContainText('Low tread')

  await winterCard.getByRole('link', { name: 'Winter Steels' }).click()
  await expect(page.getByRole('heading', { name: 'Winter Steels' })).toBeVisible()
  const treadRow = page.locator('tbody tr').first()
  await expect(treadRow).toContainText('3.2 mm')
  await expect(treadRow).toContainText('3.3 mm')
  await expect(treadRow).toContainText('3.8 mm')
  await expect(treadRow).toContainText('3.7 mm')
  await expect(treadRow).toContainText('Low tread')

  // Open the vehicle's History tab and verify the tyre swap event appears there.
  await page.getByRole('link', { name: 'History', exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/history$`))
  const historySwaps = page.getByRole('listitem').filter({ hasText: 'Tyre swap' })
  await expect(historySwaps).toHaveCount(2)
  await expect(historySwaps.filter({ hasText: '58,000 km' })).toContainText('Winter Steels')
  await expect(historySwaps.filter({ hasText: '58,000 km' })).toContainText('Unmounted: Summer Alloys')
  await expect(historySwaps.filter({ hasText: '50,000 km' })).toContainText('Summer Alloys')

  // Mixed setup (#214): mount Summer Alloys on the rear axle; Winter Steels stays on the front.
  await page.getByRole('link', { name: 'Tyres', exact: true }).click()
  await summerCard.getByRole('button', { name: 'Mount set' }).click()
  await expect(dialog).toBeVisible()
  await dialog.getByLabel('Axle').selectOption('rear')
  await expect(dialog).toContainText('Winter Steels is mounted and will be unmounted.')
  await dialog.getByLabel(/Odometer/).fill('60000')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()

  await expect(summerCard).toContainText('Mounted · rear axle')
  await expect(winterCard).toContainText('Mounted · front axle')
  const rearSwap = swapHistory.getByRole('listitem').filter({ hasText: '60,000 km' })
  await expect(rearSwap).toContainText('Mounted: Summer Alloys')
  await expect(rearSwap).toContainText('Unmounted: Winter Steels')
  await expect(rearSwap).toContainText('Rear axle')

  // Spare wheel (#236): record a space-saver, see it on the tab, then change it to none.
  const spare = page.getByRole('region', { name: 'Spare wheel' })
  await expect(spare).toContainText('No spare wheel recorded.')
  await spare.getByRole('link', { name: 'Record spare wheel' }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/tyres/spare$`))
  await page.getByLabel(/^Type/).selectOption('space_saver')
  await page.getByLabel(/^Size\b/).fill('T125/70 R16')
  await page.getByLabel('DOT code').fill('1219')
  await page.getByLabel(/^Location/).selectOption('trunk')
  await page.getByLabel(/^Pressure/).fill('4.2')
  await page.getByLabel(/^Max speed/).fill('80')
  await page.getByRole('button', { name: 'Save' }).click()

  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/tyres$`))
  await expect(spare).toContainText('Space-saver spare')
  await expect(spare).toContainText('T125/70 R16')
  await expect(spare).toContainText('DOT 1219')
  await expect(spare).toContainText('Location: Trunk well')
  await expect(spare).toContainText('Pressure: 4.2 bar')
  await expect(spare).toContainText('Max. 80 km/h')

  await spare.getByRole('link', { name: 'Edit spare wheel' }).click()
  await page.getByLabel(/^Type/).selectOption('none')
  await expect(page.getByLabel(/^Pressure/)).toBeHidden()
  await page.getByLabel(/^Last checked/).fill(new Date().toISOString().slice(0, 10))
  await page.getByRole('button', { name: 'Save' }).click()

  await expect(spare).toContainText('No spare wheel — repair kit or run-flat tyres')
  await expect(spare).not.toContainText('T125/70 R16')
  await expect(spare).toContainText('Last checked')
})
