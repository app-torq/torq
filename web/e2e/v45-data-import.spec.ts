import { expect, test, type Page } from '@playwright/test'
import { apiPost, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

interface Category {
  id: number
  builtin_key: string | null
}

async function categoryIds(page: Page): Promise<Record<string, number>> {
  const res = await page.request.get('/api/v1/service-categories')
  expect(res.ok()).toBeTruthy()
  const { items } = (await res.json()) as { items: Category[] }
  return Object.fromEntries(items.filter((c) => c.builtin_key).map((c) => [c.builtin_key, c.id]))
}

async function deleteVehicle(page: Page, id: number) {
  if (id > 0) {
    await page.request.delete(`/api/v1/vehicles/${String(id)}`, { headers })
  }
}

// Data Import (issue #103): torq JSON round-trip, LubeLogger CSV with miles & skips, and generic semicolon CSV.
// Fuel CSVs become fill-ups and switch the vehicle's fuel logging on (#216).
test.describe('V45: data import', () => {
  test('torq JSON export -> import round-trip', async ({ page }) => {
    await login(page)
    const cats = await categoryIds(page)
    const { vehicle: src } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
      make: 'Volkswagen',
      model: 'Golf V45',
      chassis_code: '1K',
      model_year: 2008,
      current_odometer_km: 150000,
    })

    let importedId = 0
    try {
      await apiPost(page.request, '/service-logs', {
        vehicle_id: src.id,
        service_date: '2025-04-10',
        odometer_km: 150500,
        notes: 'V45 annual oil service',
        items: [
          {
            category_id: cats.engine_oil,
            brand: 'Liqui Moly',
            specification: 'Top Tec 4200 5W-30',
            quantity_ml: 4500,
            quantity_unit: 'L',
            cost_cents: 6500,
          },
        ],
      })

      const { repair } = await apiPost<{ repair: { id: number } }>(page.request, '/repairs', {
        vehicle_id: src.id,
        title: 'V45 Thermostat replacement',
        procedure_notes: 'Replaced thermostat housing and bled cooling system',
      })
      await apiPost(page.request, `/repairs/${String(repair.id)}/status`, {
        status: 'completed',
        completed_on: '2025-05-12',
        completion_odometer_km: 151200,
      })

      const exportRes = await page.request.get(`/api/v1/vehicles/${String(src.id)}/history?format=json`)
      expect(exportRes.ok(), await exportRes.text()).toBeTruthy()
      const exportBody = await exportRes.text()

      await page.goto('/vehicles')
      await page.getByRole('link', { name: 'Import' }).click()
      await expect(page).toHaveURL('/import')

      await page.locator('input[type="file"]').setInputFiles({
        name: 'torq-v45-export.json',
        mimeType: 'application/json',
        buffer: Buffer.from(exportBody, 'utf8'),
      })

      const vehicleCard = page.locator('section', { has: page.getByRole('heading', { name: 'Vehicle' }) })
      await expect(vehicleCard.getByText('Volkswagen')).toBeVisible()
      await expect(vehicleCard.getByText('Golf V45')).toBeVisible()

      const previewCard = page.locator('section', { has: page.getByRole('heading', { name: 'Preview' }) })
      await expect(previewCard.locator('dl > div', { has: page.locator('dt', { hasText: 'Service entries' }) }).locator('dd')).toHaveText('1')
      await expect(previewCard.locator('dl > div', { has: page.locator('dt', { hasText: 'Completed repairs' }) }).locator('dd')).toHaveText('1')

      await page.getByRole('button', { name: 'Confirm import' }).click()
      await expect(page.getByRole('heading', { name: 'Import complete' })).toBeVisible()

      await page.getByRole('link', { name: 'Open vehicle' }).click()
      await expect(page).toHaveURL(/\/vehicles\/\d+$/)
      importedId = Number(/\/vehicles\/(\d+)$/.exec(page.url())?.[1] ?? 0)
      expect(importedId).toBeGreaterThan(0)
      expect(importedId).not.toBe(src.id)

      await page.locator(`a[href="/vehicles/${String(importedId)}/service"]`).click()
      await expect(page.getByRole('link', { name: '2025-04-10' })).toBeVisible()
      await expect(page.getByRole('cell', { name: 'Engine Oil & Filter' })).toBeVisible()
      await expect(page.getByRole('cell', { name: '150,500 km' })).toBeVisible()

      await page.locator(`a[href="/vehicles/${String(importedId)}/repairs"]`).click()
      const completedSection = page.locator('section', { has: page.getByRole('heading', { name: /Completed/ }) })
      await expect(completedSection.getByRole('link', { name: 'V45 Thermostat replacement' })).toBeVisible()
    } finally {
      await deleteVehicle(page, importedId)
      await deleteVehicle(page, src.id)
    }
  })

  test('LubeLogger Service CSV in miles with compliance skip + Fuel CSV as fill-ups', async ({ page }) => {
    await login(page)
    const { vehicle: car } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
      make: 'Honda',
      model: 'Civic V45',
      current_odometer_km: 100000,
    })

    try {
      await page.goto(`/vehicles/${String(car.id)}/import`)

      const serviceCsv = [
        'Date,Odometer,Description,Cost,Notes',
        '2024-06-15,75000,Oil change,85.50,Synthetic 0W-20',
        '2024-07-01,75200,Road tax,140.00,Annual tax',
      ].join('\n')

      await page.locator('input[type="file"]').setInputFiles({
        name: 'lubelogger-service.csv',
        mimeType: 'text/csv',
        buffer: Buffer.from(serviceCsv, 'utf8'),
      })

      await page.getByLabel('Distance unit').selectOption('mi')

      await expect(page.getByText(/Skipped compliance records:\s*1/)).toBeVisible()
      const taxRow = page.locator('tbody tr', { hasText: 'Road tax' })
      await expect(taxRow.getByText('Compliance skipped')).toBeVisible()

      const oilRow = page.locator('tbody tr', { hasText: 'Oil change' })
      await expect(oilRow.getByText('120,701 km')).toBeVisible()
      await expect(oilRow.getByText('Ready')).toBeVisible()

      const confirmBtn = page.getByRole('button', { name: 'Confirm import' })
      await expect(confirmBtn).toBeEnabled()
      await confirmBtn.click()
      await expect(page.getByRole('heading', { name: 'Import complete' })).toBeVisible()

      // Start over and upload a LubeLogger Fuel CSV.
      await page.getByRole('button', { name: 'Start over' }).click()
      const fuelCsv = [
        'Date,Odometer,FuelConsumed,Cost,Notes',
        '2024-08-01,75500,42.5,68.00,V45 Aral',
      ].join('\n')

      await page.locator('input[type="file"]').setInputFiles({
        name: 'lubelogger-fuel.csv',
        mimeType: 'text/csv',
        buffer: Buffer.from(fuelCsv, 'utf8'),
      })

      await page.getByLabel('Distance unit').selectOption('mi')
      await page.getByLabel('Amounts are in').selectOption('l')

      // Fuel logging is off for the new vehicle; the admin may switch it on.
      await expect(page.getByText('Fuel logging is off for this vehicle. Importing switches it on.')).toBeVisible()
      await expect(page.getByText(/Skipped fuel records/)).toHaveCount(0)
      await expect(page.getByLabel('Type 1')).toHaveValue('fill_up')
      const fuelRow = page.locator('tbody tr', { hasText: 'V45 Aral' })
      await expect(fuelRow.getByText('121,505 km')).toBeVisible()
      await expect(fuelRow.getByText('Ready')).toBeVisible()

      const fuelPreview = page.locator('section', { has: page.getByRole('heading', { name: 'Preview' }) })
      await expect(fuelPreview.locator('dl > div', { has: page.locator('dt', { hasText: 'Fill-ups' }) }).locator('dd')).toHaveText('1')

      const fuelConfirm = page.getByRole('button', { name: 'Confirm import' })
      await expect(fuelConfirm).toBeEnabled()
      await fuelConfirm.click()
      await expect(page.getByRole('heading', { name: 'Import complete' })).toBeVisible()
      await expect(page.getByText('Fuel logging was switched on for this vehicle.')).toBeVisible()

      // The fill-up shows up in the vehicle's fuel log.
      await page.goto(`/vehicles/${String(car.id)}/fuel`)
      const fillUps = page.getByRole('region', { name: 'Fill-ups' })
      await expect(fillUps.getByText('121,505 km').first()).toBeVisible()
      await expect(fillUps.getByText('V45 Aral').first()).toBeVisible()

      // Verify only the imported service entry appears on the vehicle's Service Logbook.
      await page.goto(`/vehicles/${String(car.id)}/service`)
      await expect(page.getByRole('link', { name: '2024-06-15' })).toBeVisible()
      await expect(page.getByRole('cell', { name: '120,701 km' })).toBeVisible()
      await expect(page.getByText('€85.50')).toBeVisible()
      await expect(page.getByRole('link', { name: '2024-07-01' })).toHaveCount(0)
      await expect(page.getByRole('link', { name: '2024-08-01' })).toHaveCount(0)
    } finally {
      await deleteVehicle(page, car.id)
    }
  })

  test('Generic CSV with semicolon delimiter imported as Self-Repair Log', async ({ page }) => {
    await login(page)
    const { vehicle: car } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
      make: 'Toyota',
      model: 'Corolla V45',
      current_odometer_km: 130000,
    })

    try {
      await page.goto(`/vehicles/${String(car.id)}/import`)
      await page.getByRole('tab', { name: 'Generic CSV' }).click()

      const semicolonCsv = [
        'Date;Odometer;Description;Cost;Notes',
        '2024-09-20;132400;Replace alternator belt;95.00;Contitech 6PK1555',
      ].join('\n')

      await page.locator('input[type="file"]').setInputFiles({
        name: 'repairs-semicolon.csv',
        mimeType: 'text/csv',
        buffer: Buffer.from(semicolonCsv, 'utf8'),
      })

      const row = page.locator('tbody tr', { hasText: 'Replace alternator belt' })
      await expect(row.getByText('132,400 km')).toBeVisible()
      await expect(row.getByText('€95.00')).toBeVisible()

      await page.getByLabel('Type 1').selectOption('repair')
      const previewCard = page.locator('section', { has: page.getByRole('heading', { name: 'Preview' }) })
      await expect(previewCard.locator('dl > div', { has: page.locator('dt', { hasText: 'Completed repairs' }) }).locator('dd')).toHaveText('1')

      const confirmBtn = page.getByRole('button', { name: 'Confirm import' })
      await expect(confirmBtn).toBeEnabled()
      await confirmBtn.click()
      await expect(page.getByRole('heading', { name: 'Import complete' })).toBeVisible()

      await page.getByRole('link', { name: 'Open vehicle' }).click()
      await page.locator(`a[href="/vehicles/${String(car.id)}/repairs"]`).click()
      const completedSection = page.locator('section', { has: page.getByRole('heading', { name: /Completed/ }) })
      await expect(completedSection.getByRole('link', { name: 'Replace alternator belt' })).toBeVisible()
    } finally {
      await deleteVehicle(page, car.id)
    }
  })
})
