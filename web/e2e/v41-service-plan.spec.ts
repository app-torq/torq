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

/** Adds a category to the plan form and fills its last row. */
async function addItem(page: Page, category: string, values: { distance?: string; months?: string; note?: string }) {
  await page.getByLabel('Category to add').selectOption({ label: category })
  await page.getByRole('button', { name: 'Add category' }).click()
  const row = page.locator('li').filter({ hasText: category }).last()
  if (values.distance) await row.getByRole('textbox', { name: /^Every \(distance\)/ }).fill(values.distance)
  if (values.months) await row.getByRole('textbox', { name: /^Every \(months\)/ }).fill(values.months)
  if (values.note) await row.getByRole('textbox', { name: /^Note/ }).fill(values.note)
}

// Motorcycles, second iteration (issue #28): service plan, parts, small lengths.
test('V41: service plan, reminders from it, parts and small lengths in inches', async ({ page }) => {
  await login(page)
  const cats = await categoryIds(page)
  const { vehicle: bike } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    vehicle_type: 'motorcycle', make: 'Yamaha', model: 'MT-07', model_year: 2018, fuel_type: 'petrol', current_odometer_km: 12000,
  })
  // An engine oil reminder exists before the plan.
  await apiPost(page.request, '/reminders', { vehicle_id: bike.id, service_category_id: cats.engine_oil, interval_km: 8000 })

  // Enter the manual's intervals, save, reload.
  await page.goto(`/vehicles/${String(bike.id)}/reminders`)
  await expect(page.getByText("No plan yet: enter your manual's intervals once.")).toBeVisible()
  await page.getByRole('link', { name: 'Edit plan' }).click()
  await expect(page.getByRole('heading', { name: 'Service plan' })).toBeVisible()
  await addItem(page, 'Engine Oil & Filter', { distance: '10000', months: '12' })
  await addItem(page, 'Valve Clearance Check', { distance: '40000', note: 'check, adjust if needed' })
  await addItem(page, 'Fork Service', { distance: '30000' })
  await page.getByRole('button', { name: 'Save plan' }).click()
  await expect(page.getByRole('button', { name: 'Save plan' })).toBeDisabled()
  await page.reload()
  await expect(page.getByRole('textbox', { name: /^Note/ }).nth(1)).toHaveValue('check, adjust if needed')
  await expect(page.getByText(/^Reminder: Every 8,000 km/)).toBeVisible()

  // Create reminders; engine oil is skipped, a second run creates nothing.
  await page.getByRole('button', { name: 'Create reminders' }).click()
  await expect(page.getByText('2 reminders created.')).toBeVisible()
  await expect(page.getByText('Engine Oil & Filter: already has a reminder')).toBeVisible()
  await page.getByRole('button', { name: 'Create reminders' }).click()
  await expect(page.getByText('No reminders created.')).toBeVisible()

  // The plan's interval goes to the existing reminder only on request.
  await page.getByRole('button', { name: 'Apply to reminder' }).click()
  await expect(page.getByText('Reminder updated.')).toBeVisible()
  await expect(page.getByText('Reminder matches the plan')).toHaveCount(3)

  // A new reminder takes the plan's interval, not the category default.
  await addItem(page, 'Coolant', { months: '36' })
  await page.getByRole('button', { name: 'Save plan' }).click()
  await expect(page.getByRole('button', { name: 'Save plan' })).toBeDisabled()
  await page.getByRole('link', { name: 'Back to reminders' }).click()
  await expect(page.getByText("3 items from the owner's manual").or(page.getByText("4 items from the owner's manual"))).toBeVisible()
  await page.getByRole('button', { name: 'Add reminder' }).click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Service category').selectOption({ label: 'Coolant' })
  await expect(form.getByRole('textbox', { name: /^Every/ }).nth(1)).toHaveValue('36')
  await form.getByRole('button', { name: 'Cancel' }).click()

  // The plan at a glance (#131): last done and what's left per item.
  // A few days back, so no time zone makes it a future date.
  const doneOn = new Date(Date.now() - 3 * 86_400_000).toISOString().slice(0, 10)
  await apiPost(page.request, '/service-logs', { vehicle_id: bike.id, service_date: doneOn, odometer_km: 12500, items: [{ category_id: cats.engine_oil }] })
  await page.reload()
  await page.getByRole('button', { name: 'Show plan' }).click()
  const overview = page.getByRole('list', { name: 'Service plan' })
  await expect(overview.getByRole('listitem').filter({ hasText: 'Fork Service' })).toContainText('Never done')
  const oil = overview.getByRole('listitem').filter({ hasText: 'Engine Oil & Filter' })
  await expect(oil).toContainText(/Last done .+ at 12,500\s?km/)
  await expect(oil).toContainText(/10,000\s?km left/)
  await expect(page.getByRole('button', { name: 'Hide plan' })).toHaveAttribute('aria-expanded', 'true')

  // A diesel car offers tyre sizes and the oil filter, no spark plugs and no suspension.
  const { vehicle: car } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'Mercedes-Benz', model: 'C 220 CDI', fuel_type: 'diesel', current_odometer_km: 214500,
  })
  await page.goto(`/vehicles/${String(car.id)}/specs`)
  await page.getByRole('button', { name: 'Edit specs' }).click()
  const specs = page.getByRole('dialog')
  await expect(specs.getByRole('textbox', { name: 'Front tire' })).toBeVisible()
  await expect(specs.getByRole('textbox', { name: 'Oil filter part number' })).toBeVisible()
  await expect(specs.getByRole('textbox', { name: 'Spark plug type' })).toHaveCount(0)
  await expect(specs.getByText('Suspension')).toHaveCount(0)
  await specs.getByRole('textbox', { name: 'Front tire' }).fill('225/45 R17 94W')
  await specs.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Tire sizes: 225/45 R17 94W / —')).toBeVisible()

  // Small lengths in inches; typed inches are stored in mm.
  await page.goto('/settings/preferences')
  await page.getByLabel('Small lengths').selectOption('in')
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(page.getByLabel('Small lengths')).toHaveValue('in')
  try {
    await page.goto(`/vehicles/${String(bike.id)}/specs`)
    await page.getByRole('button', { name: 'Edit specs' }).click()
    await specs.getByRole('textbox', { name: 'Electrode gap', exact: true }).fill('0.035')
    await specs.getByRole('textbox', { name: /^Sag/ }).first().fill('1.38')
    await specs.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText(/gap 0\.035 in/)).toBeVisible()
    const res = await page.request.get(`/api/v1/vehicles/${String(bike.id)}/specs`)
    const { specs: stored } = (await res.json()) as { specs: { parts: { spark_plug_gap_min_mm: number }; suspension: { sag_front_mm: number } } }
    expect(stored.parts.spark_plug_gap_min_mm).toBeCloseTo(0.889, 3)
    expect(stored.suspension.sag_front_mm).toBeCloseTo(35.05, 2)
  } finally {
    // Later specs expect millimetres.
    const back = await page.request.patch('/api/v1/me/preferences', { data: { length_unit: 'mm' }, headers })
    expect(back.ok()).toBeTruthy()
  }
})

// Parts from the spec sheet (issue #130): filled on request, only into empty fields.
test('V41: plan parts filled from the spec sheet', async ({ page }) => {
  await login(page)
  const { vehicle: car } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'Volkswagen', model: 'Golf', fuel_type: 'petrol', current_odometer_km: 90000,
  })
  const put = await page.request.put(`/api/v1/vehicles/${String(car.id)}/specs`, {
    data: {
      engine_oil_viscosity: '5W-30', engine_oil_spec: 'VW 504 00', engine_oil_capacity_ml: 4700,
      parts: { oil_filter_part_number: '06L115562B' },
    },
    headers,
  })
  expect(put.ok()).toBeTruthy()

  await page.goto(`/vehicles/${String(car.id)}/reminders/plan`)
  await expect(page.getByRole('heading', { name: 'Service plan' })).toBeVisible()
  await addItem(page, 'Engine Oil & Filter', { months: '12' })
  const row = page.locator('li').filter({ hasText: 'Engine Oil & Filter' }).last()
  await expect(row.getByText(/^Spec sheet: 5W-30 VW 504 00 · 4\.7 L · 06L115562B$/)).toBeVisible()
  await row.getByRole('textbox', { name: /^Brand/ }).fill('Castrol')
  await row.getByRole('button', { name: 'From spec sheet' }).click()
  await expect(row.getByRole('textbox', { name: /^Brand/ })).toHaveValue('Castrol')
  await expect(row.getByRole('textbox', { name: /^Specification/ })).toHaveValue('5W-30 VW 504 00')
  await expect(row.getByRole('textbox', { name: /^Quantity/ })).toHaveValue('4.7')
  await expect(row.getByRole('textbox', { name: /^OEM part/ })).toHaveValue('06L115562B')
  await expect(row.getByRole('button', { name: 'From spec sheet' })).toBeDisabled()
  await expect(page.getByRole('button', { name: 'Fill all from spec sheet' })).toBeDisabled()

  await page.getByRole('button', { name: 'Save plan' }).click()
  await expect(page.getByRole('button', { name: 'Save plan' })).toBeDisabled()
  await page.reload()
  const saved = page.locator('li').filter({ hasText: 'Engine Oil & Filter' }).last()
  await expect(saved.getByRole('textbox', { name: /^Specification/ })).toHaveValue('5W-30 VW 504 00')
  await expect(saved.getByRole('textbox', { name: /^Quantity/ })).toHaveValue('4.7')
  await expect(saved.getByRole('textbox', { name: /^OEM part/ })).toHaveValue('06L115562B')
})
