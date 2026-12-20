import { expect, test, type Page } from '@playwright/test'
import { apiPost, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

// A valid 1x1 PNG.
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  'base64',
)

async function setup(page: Page, model: string, extra: Record<string, unknown> = {}): Promise<string> {
  await login(page)
  const pref = await page.request.patch('/api/v1/me/preferences', {
    data: { locale: 'en', date_format: 'YYYY-MM-DD', distance_unit: 'km', length_unit: 'mm', number_format: 'point' },
    headers,
  })
  expect(pref.ok()).toBeTruthy()
  const { vehicle } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'Volvo', model, current_odometer_km: 120000, ...extra,
  })
  return String(vehicle.id)
}

function isoDate(d: Date): string {
  return `${String(d.getFullYear())}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/** Clicks the outline at a position relative to its box, 0–1 on each axis. */
async function tapOutline(page: Page, x: number, y: number) {
  const frame = page.getByTestId('damage-map-frame')
  const box = await frame.boundingBox()
  if (!box) throw new Error('damage map frame not laid out')
  await frame.click({ position: { x: box.width * x, y: box.height * y } })
}

// #187: place a mark with a photo, link one to a report finding, mark fixed, delete.
test('V53: damage map', async ({ page }) => {
  const vid = await setup(page, 'V70 damage map')

  await page.goto(`/vehicles/${vid}`)
  await page.getByRole('link', { name: 'Condition', exact: true }).click()
  await page.getByRole('link', { name: /Damage map/ }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vid}/condition/damage-map$`))

  const views = page.getByRole('radiogroup', { name: 'View' })
  await views.getByRole('radio', { name: /^Left side/ }).click()
  await tapOutline(page, 0.7, 0.5)

  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('New mark · Left side')
  await dialog.getByRole('radio', { name: 'Rust' }).click()
  await dialog.getByLabel('Note').fill('Rust bubble at rear arch')
  await dialog.getByRole('button', { name: 'Save' }).click()

  // The new mark stays open for photos.
  await expect(dialog).toContainText('Mark · Left side')
  await dialog.locator('input[type="file"]').setInputFiles({ name: 'arch.png', mimeType: 'image/png', buffer: PNG })
  await expect(dialog.getByRole('img', { name: 'arch.png' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toBeHidden()

  const marksOnView = page.getByRole('list', { name: 'Marks on Left side' })
  const list = page.getByRole('list', { name: 'Marks', exact: true })
  await expect(marksOnView.getByRole('button', { name: 'Rust: Rust bubble at rear arch' })).toBeVisible()
  const first = list.getByRole('listitem').filter({ hasText: 'Rust bubble at rear arch' })
  await expect(first).toContainText('Left side')
  await expect(first).toContainText('1 photo')
  await expect(views.getByRole('radio', { name: 'Left side, 1 open mark' })).toBeVisible()

  await page.reload()
  await views.getByRole('radio', { name: /^Left side/ }).click()
  await expect(marksOnView.getByRole('button', { name: 'Rust: Rust bubble at rear arch' })).toBeVisible()

  // A report finding placed on the map.
  const { condition_report: report } = await apiPost<{ condition_report: { id: number } }>(
    page.request, `/vehicles/${vid}/condition-reports`, { report_date: isoDate(new Date()), areas: [{ area: 'body_paint', rating: 'poor', note: '' }] },
  )
  await apiPost(page.request, `/condition-reports/${String(report.id)}/areas/body_paint/findings`, {
    description: 'Dent in front door',
  })
  const reportUrl = `/vehicles/${vid}/condition/${String(report.id)}`
  await page.goto(reportUrl)
  const finding = page.getByRole('listitem').filter({ hasText: 'Dent in front door' })
  await finding.getByRole('link', { name: 'Mark on damage map' }).click()
  await expect(page).toHaveURL(/\/damage-map\?finding=\d+$/)
  await expect(page.getByText(/Tap the outline to mark this finding: Dent in front door/)).toBeVisible()
  await views.getByRole('radio', { name: /^Left side/ }).click()
  await tapOutline(page, 0.35, 0.45)
  await expect(dialog.getByRole('radio', { name: 'Damage' })).toHaveAttribute('aria-checked', 'true')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toContainText('Mark · Left side')
  await expect(dialog).toContainText(/Finding of .* · Body and paint/)
  await expect(dialog.getByRole('link', { name: 'Open the report' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toBeHidden()
  await expect(views.getByRole('radio', { name: 'Left side, 2 open marks' })).toBeVisible()

  await page.goto(reportUrl)
  const onMap = finding.getByRole('link', { name: 'On the damage map' })
  await expect(onMap).toHaveAttribute('href', new RegExp(`/vehicles/${vid}/condition/damage-map\\?mark=\\d+$`))
  await onMap.click()
  await expect(dialog).toContainText('Dent in front door')
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toBeHidden()

  // Fixed marks are hidden until "Show fixed".
  await list.getByRole('button', { name: /Rust bubble at rear arch/ }).click()
  await dialog.getByRole('checkbox', { name: 'Fixed' }).check()
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await expect(list.getByText('Rust bubble at rear arch')).toHaveCount(0)
  await expect(marksOnView.getByRole('button', { name: /Rust bubble/ })).toHaveCount(0)
  await expect(views.getByRole('radio', { name: 'Left side, 1 open mark' })).toBeVisible()
  await page.getByRole('checkbox', { name: 'Show fixed' }).check()
  await expect(list.getByText('Rust bubble at rear arch')).toBeVisible()
  await expect(marksOnView.getByRole('button', { name: 'Rust: Rust bubble at rear arch (fixed)' })).toBeVisible()


  // Delete the finding's mark.
  await list.getByRole('button', { name: /Dent in front door/ }).click()
  await dialog.getByRole('button', { name: 'Delete mark' }).click()
  await expect(page.getByRole('heading', { name: 'Delete mark?' })).toBeVisible()
  await page.getByRole('button', { name: 'Delete', exact: true }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(list.getByText('Dent in front door')).toHaveCount(0)
  await expect(marksOnView.getByRole('button', { name: /Dent in front door/ })).toHaveCount(0)
})

// #187: a motorcycle gets its own outline.
test('V53: damage map of a motorcycle', async ({ page }) => {
  const vid = await setup(page, 'Motorcycle damage map', { vehicle_type: 'motorcycle' })
  await page.goto(`/vehicles/${vid}/condition/damage-map`)
  await expect(page.locator('[data-outline="motorcycle-top"]')).toBeAttached()
  await page.getByRole('radiogroup', { name: 'View' }).getByRole('radio', { name: /^Left side/ }).click()
  await expect(page.locator('[data-outline="motorcycle-left"]')).toBeAttached()
})
