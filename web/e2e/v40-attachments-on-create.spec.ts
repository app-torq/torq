import { expect, test } from '@playwright/test'
import { createVehicle, login } from './helpers'

const pdf = Buffer.from('%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n')

// Issue #90: files can be added while creating a service entry or an
// accessory; they are uploaded once the record is saved.
test('V40: attachments when creating a service entry and an accessory', async ({ page }) => {
  await login(page)
  const vid = String(await createVehicle(page.request, 120000, 'Attachments on create'))

  await page.goto(`/service/new?vehicle=${vid}`)
  await page.getByLabel('Odometer').fill('120500')
  await page.getByLabel('Category').selectOption({ label: 'Engine Oil & Filter' })
  await page.locator('input[type="file"]').setInputFiles([
    { name: 'invoice.pdf', mimeType: 'application/pdf', buffer: pdf },
    { name: 'manual.pdf', mimeType: 'application/pdf', buffer: pdf },
  ])
  const queued = page.getByRole('list', { name: 'Files to upload' })
  await expect(queued.getByRole('listitem')).toHaveCount(2)
  await page.getByRole('button', { name: 'Remove manual.pdf' }).click()
  await expect(queued.getByRole('listitem')).toHaveCount(1)
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('heading', { name: 'Service entry' })).toBeVisible()
  await expect(page.getByText('invoice.pdf').first()).toBeVisible()
  await expect(page.getByText('manual.pdf')).toHaveCount(0)

  await page.goto(`/vehicles/${vid}/accessories/new`)
  await page.getByLabel('Name').fill('Roof box')
  await page.getByLabel('Fitted on').fill('2026-05-01')
  await page.locator('input[type="file"]').setInputFiles({ name: 'roof-box.pdf', mimeType: 'application/pdf', buffer: pdf })
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('heading', { name: 'Roof box' })).toBeVisible()
  await expect(page.getByText('roof-box.pdf').first()).toBeVisible()

  // Editing keeps the files on the record's page, not in the form.
  await page.goto(page.url() + '/edit')
  await expect(page.getByLabel('Name')).toHaveValue('Roof box')
  await expect(page.locator('input[type="file"]')).toHaveCount(0)
})
