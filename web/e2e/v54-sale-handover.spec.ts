import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '@playwright/test'
import { apiPost, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  'base64',
)

async function deleteVehicle(page: Page, id: number) {
  if (id > 0) await page.request.delete(`/api/v1/vehicles/${String(id)}`, { headers })
}

// #188: mark a vehicle as sold, download the handover package, import it as the buyer would, restore the sale.
test('V54: sale and handover package', async ({ page }) => {
  await login(page)
  const pref = await page.request.patch('/api/v1/me/preferences', {
    data: { locale: 'en', date_format: 'YYYY-MM-DD', distance_unit: 'km', number_format: 'point' },
    headers,
  })
  expect(pref.ok()).toBeTruthy()

  const { vehicle: src } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'Saab', model: '9-3 V54', model_year: 2006, current_odometer_km: 180000,
  })
  const vid = String(src.id)
  let importedId = 0
  try {
    const cats = await page.request.get('/api/v1/service-categories')
    const { items: catItems } = (await cats.json()) as { items: { id: number; builtin_key: string | null }[] }
    const oil = catItems.find((c) => c.builtin_key === 'engine_oil')?.id
    const { service_log: log } = await apiPost<{ service_log: { id: number } }>(page.request, '/service-logs', {
      vehicle_id: src.id, service_date: '2025-03-01', odometer_km: 179000, notes: 'V54 service',
      items: [{ category_id: oil }],
    })
    const up = await page.request.post(`/api/v1/service-logs/${String(log.id)}/attachments`, {
      headers, multipart: { file: { name: 'v54-receipt.png', mimeType: 'image/png', buffer: PNG } },
    })
    expect(up.ok(), await up.text()).toBeTruthy()

    // Mark as sold.
    await page.goto(`/vehicles/${vid}`)
    await page.getByRole('button', { name: 'Mark as sold' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Odometer at sale').fill('181500')
    await dialog.getByLabel('Sale price').fill('4500')
    await dialog.getByRole('button', { name: 'Mark as sold' }).click()
    await expect(dialog.getByText('Sold. Download the handover package for the buyer?')).toBeVisible()
    await dialog.getByRole('button', { name: 'Close' }).last().click()
    await expect(dialog).toBeHidden()

    await expect(page.getByText(/Sold on \d{4}-\d{2}-\d{2} at 181,500 km for €4,500\.00/)).toBeVisible()
    await expect(page.getByText('Sold', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Correct sale' })).toBeVisible()

    // No longer in the active list; listed under Archived with the Sold badge.
    await page.goto('/vehicles')
    await expect(page.getByRole('button', { name: 'Active' })).toHaveAttribute('aria-pressed', 'true')
    await expect(page.locator(`a[href="/vehicles/${vid}"]`)).toHaveCount(0)
    await page.getByRole('button', { name: 'Archived' }).click()
    const card = page.locator(`a[href="/vehicles/${vid}"]`)
    await expect(card.getByText('Sold', { exact: true })).toBeVisible()

    // Handover package with every document.
    await page.goto(`/vehicles/${vid}`)
    await page.getByRole('button', { name: 'Handover package' }).click()
    const hd = page.getByRole('dialog')
    await expect(hd.getByText('v54-receipt.png')).toBeVisible()
    await hd.getByRole('button', { name: 'Select all' }).click()
    await expect(hd.getByText(/1 document selected/)).toBeVisible()
    const downloadPromise = page.waitForEvent('download')
    await hd.getByRole('link', { name: 'Download package' }).click()
    const download = await downloadPromise
    const zipPath = test.info().outputPath('handover.zip')
    await download.saveAs(zipPath)
    const zip = await readFile(zipPath)
    expect(zip.length).toBeGreaterThan(0)
    expect(zip.subarray(0, 2).toString('latin1')).toBe('PK')
    const names = zip.toString('latin1')
    expect(names).toMatch(/\.pdf/)
    expect(names).toMatch(/\.json/)
    expect(names).toContain('v54-receipt.png')
    await hd.getByRole('button', { name: 'Close' }).last().click()

    // The buyer imports the package.
    await page.goto('/import')
    await page.locator('input[type="file"]').setInputFiles({ name: 'handover.zip', mimeType: 'application/zip', buffer: zip })
    const vehicleCard = page.locator('section', { has: page.getByRole('heading', { name: 'Vehicle' }) })
    await expect(vehicleCard.getByText('Saab')).toBeVisible()
    await expect(vehicleCard.getByText('9-3 V54')).toBeVisible()
    await page.getByRole('button', { name: 'Confirm import' }).click()
    await expect(page.getByRole('heading', { name: 'Import complete' })).toBeVisible()
    await page.getByRole('link', { name: 'Open vehicle' }).click()
    await expect(page).toHaveURL(/\/vehicles\/\d+$/)
    importedId = Number(/\/vehicles\/(\d+)$/.exec(page.url())?.[1] ?? 0)
    expect(importedId).toBeGreaterThan(0)
    expect(importedId).not.toBe(src.id)
    await expect(page.getByRole('button', { name: 'Mark as sold' })).toBeVisible()
    await expect(page.getByText('Sold', { exact: true })).toHaveCount(0)

    // Restore the sold vehicle.
    await page.goto(`/vehicles/${vid}`)
    await page.getByRole('button', { name: 'Restore' }).click()
    await expect(page.getByRole('button', { name: 'Mark as sold' })).toBeVisible()
    await expect(page.getByText(/Sold on/)).toHaveCount(0)
    await expect(page.getByText('Sold', { exact: true })).toHaveCount(0)
    await page.goto('/vehicles')
    await expect(page.locator(`a[href="/vehicles/${vid}"]`)).toBeVisible()
  } finally {
    await deleteVehicle(page, importedId)
    await deleteVehicle(page, src.id)
  }
})
