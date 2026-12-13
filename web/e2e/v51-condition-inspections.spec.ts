import { expect, test, type Page } from '@playwright/test'
import { apiPost, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

// A valid 1x1 PNG.
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  'base64',
)

function isoDate(d: Date): string {
  return `${String(d.getFullYear())}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

async function setup(page: Page, model: string): Promise<string> {
  await login(page)
  const pref = await page.request.patch('/api/v1/me/preferences', {
    data: { locale: 'en', date_format: 'YYYY-MM-DD', distance_unit: 'km', length_unit: 'mm', number_format: 'point' },
    headers,
  })
  expect(pref.ok()).toBeTruthy()
  const { vehicle } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'Volvo', model, current_odometer_km: 120000,
  })
  return String(vehicle.id)
}

// #186: a condition report with ratings, a tread depth, a finding with a
// photo and a repair project made from it; then a comparison of two reports.
test('V51: condition report', async ({ page }) => {
  const vid = await setup(page, 'V70 condition')

  await page.goto(`/vehicles/${vid}`)
  await page.getByRole('link', { name: 'Condition', exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/condition$`))

  await page.getByRole('button', { name: 'New report' }).first().click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('radiogroup', { name: 'Rating of Underbody and rust' }).getByRole('radio', { name: 'Poor' }).click()
  await dialog.getByRole('radiogroup', { name: 'Rating of Body and paint' }).getByRole('radio', { name: 'Good' }).click()
  await dialog.getByLabel('Tread depth, Front left').fill('5.5')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/condition/\\d+$`))

  // A finding under Underbody and rust, with a photo and a repair project.
  const underbody = page.getByRole('region', { name: 'Underbody and rust' })
  await underbody.getByRole('button', { name: 'Add finding' }).click()
  const fd = page.getByRole('dialog')
  await fd.getByLabel('Finding').fill('Rust starting at rear wheel arch')
  await fd.getByRole('button', { name: 'Save' }).click()
  await expect(fd).toBeHidden()
  const finding = underbody.getByRole('listitem').filter({ hasText: 'Rust starting at rear wheel arch' })
  await expect(finding).toBeVisible()

  await finding.locator('input[type="file"]').setInputFiles({ name: 'rust.png', mimeType: 'image/png', buffer: PNG })
  await expect(finding.getByRole('img', { name: 'rust.png' })).toBeVisible()

  await finding.getByRole('button', { name: 'Create repair project' }).click()
  const repairLink = finding.locator('a[href^="/repairs/"]')
  await expect(repairLink).toBeVisible()
  await expect(finding.getByRole('button', { name: 'Create repair project' })).toHaveCount(0)

  await repairLink.click()
  await expect(page).toHaveURL(/\/repairs\/\d+$/)
  await expect(page.getByText(/From condition report of .* · Underbody and rust/)).toBeVisible()
  await expect(page.getByRole('img', { name: 'rust.png' })).toHaveCount(1)

  // An older report via the API with the opposite ratings.
  const older = new Date()
  older.setDate(older.getDate() - 30)
  await apiPost(page.request, `/vehicles/${vid}/condition-reports`, {
    report_date: isoDate(older),
    areas: [
      { area: 'underbody_rust', rating: 'good', note: '' },
      { area: 'body_paint', rating: 'poor', note: '' },
    ],
  })

  await page.goto(`/vehicles/${vid}/condition`)
  await page.getByRole('button', { name: 'Compare' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Compare' }).click()
  await expect(page).toHaveURL(/\/condition\/compare\?a=\d+&b=\d+$/)
  await expect(page.getByText('Worse', { exact: true })).toBeVisible()
  await expect(page.getByText('Better', { exact: true })).toBeVisible()
})

// #186: switch inspections on, add a type, record an inspection with a
// defect, see the due state and the reminder, then switch it off again.
test('V51: inspections', async ({ page }) => {
  const vid = await setup(page, 'V70 inspections')

  await page.goto(`/vehicles/${vid}`)
  await expect(page.getByRole('link', { name: 'Inspections', exact: true })).toHaveCount(0)

  await page.getByRole('link', { name: 'Edit', exact: true }).click()
  await page.getByRole('checkbox', { name: 'Inspections', exact: true }).check()
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}$`))

  await page.getByRole('link', { name: 'Inspections', exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/inspections$`))

  await page.getByRole('button', { name: 'Add inspection type' }).first().click()
  const td = page.getByRole('dialog')
  await td.getByLabel('Name').fill('HU')
  await td.getByLabel('Interval (months)').fill('24')
  // 23 months back leaves about 30 days; a wider lead keeps "due soon" stable.
  await td.getByLabel(/Remind days before/).fill('60')
  await td.getByRole('button', { name: 'Save' }).click()
  await expect(td).toBeHidden()

  const card = page.getByRole('listitem', { name: 'HU' })
  await card.getByRole('button', { name: 'Record inspection' }).click()
  const d = page.getByRole('dialog')
  const date = new Date()
  date.setMonth(date.getMonth() - 23)
  await d.getByLabel('Date', { exact: true }).fill(isoDate(date))
  await d.getByRole('radio', { name: 'Passed with defects' }).click()
  await d.getByRole('button', { name: 'Add defect' }).click()
  await d.getByLabel('Defect 1', { exact: true }).fill('Headlight aim')
  await d.getByRole('button', { name: 'Save' }).click()
  await expect(d).toBeHidden()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/inspections/\\d+$`))

  await page.goto(`/vehicles/${vid}/inspections`)
  await expect(card.getByText(/\d{4}-\d{2}-\d{2}/).first()).toBeVisible()
  await expect(card.getByText('Due soon')).toBeVisible()

  await page.goto('/reminders')
  const reminder = page.getByRole('listitem').filter({ hasText: 'HU' }).filter({ hasText: 'V70 inspections' })
  await expect(reminder.getByRole('link', { name: 'Record inspection' })).toBeVisible()
  await expect(reminder.getByRole('button', { name: 'Done' })).toHaveCount(0)

  await page.goto(`/vehicles/${vid}/edit`)
  await page.getByRole('checkbox', { name: 'Inspections', exact: true }).uncheck()
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}$`))
  await expect(page.getByRole('link', { name: 'Inspections', exact: true })).toHaveCount(0)
})
