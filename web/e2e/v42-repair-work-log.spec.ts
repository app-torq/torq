import { expect, test } from '@playwright/test'
import { createVehicle, login } from './helpers'

// 1x1 transparent PNG.
const png = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  'base64',
)

// Issue #100: chronological work log diary for repair projects with optional
// time tracking and linked photos that stay on the project if an entry is deleted.
test('V42: repair project work log entries, time totals, and linked photos', async ({ page }) => {
  await login(page)
  const vid = await createVehicle(page.request, 145000, 'Work Log E2E')

  await page.goto(`/vehicles/${String(vid)}/repairs`)
  await page.getByRole('button', { name: 'New project' }).click()
  const createDialog = page.getByRole('dialog')
  await createDialog.getByRole('textbox', { name: 'Title' }).fill('Valve cover gasket')
  await createDialog.getByRole('button', { name: 'Create' }).click()
  await expect(page.getByRole('heading', { name: 'Valve cover gasket' })).toBeVisible()

  const workLogCard = page.locator('section', { has: page.getByRole('heading', { name: 'Work log', exact: true }) })
  const galleryCard = page.locator('section', { has: page.getByRole('heading', { name: 'Photos, manuals & invoices', exact: true }) })
  const timeLoggedMeta = page.locator('dl div', { has: page.locator('dt', { hasText: 'Time logged' }) })

  // Add a work log entry with duration and an attached PNG photo.
  await workLogCard.getByRole('textbox', { name: 'Date' }).fill('2026-11-10')
  await workLogCard.getByLabel('Hours').fill('1')
  await workLogCard.getByLabel('Minutes').fill('30')
  await workLogCard.getByLabel('What was done').fill('Pulled valve cover and checked gasket')
  await workLogCard.locator('input[type="file"]').setInputFiles({
    name: 'gasket-check.png',
    mimeType: 'image/png',
    buffer: png,
  })
  await workLogCard.getByRole('button', { name: 'Add entry' }).click()

  const entry = workLogCard.locator('li', { hasText: 'Pulled valve cover and checked gasket' })
  await expect(entry).toBeVisible()
  await expect(entry.getByText('1 h 30 min')).toBeVisible()
  await expect(entry.getByText('gasket-check.png')).toBeVisible()
  await expect(entry.locator('img[alt="gasket-check.png"]')).toBeVisible()

  await expect(galleryCard.getByText('gasket-check.png')).toBeVisible()
  await expect(galleryCard.locator('img[alt="gasket-check.png"]')).toBeVisible()
  await expect(timeLoggedMeta.locator('dd')).toHaveText('1 h 30 min')

  // Board and list views show the project's logged total time.
  await page.goto('/repairs')
  await page.getByRole('button', { name: 'Board' }).click()
  const card = page.locator('li', { hasText: 'Valve cover gasket' }).filter({ hasText: 'Work Log E2E' })
  await expect(card.getByText('1 h 30 min')).toBeVisible()

  await page.getByRole('button', { name: 'List' }).click()
  const row = page.getByRole('row').filter({ hasText: 'Valve cover gasket' }).filter({ hasText: 'Work Log E2E' })
  await expect(row.getByText('1 h 30 min')).toBeVisible()

  // Navigate back to the project and edit the entry.
  await row.getByRole('link', { name: 'Valve cover gasket' }).click()
  await expect(page.getByRole('heading', { name: 'Valve cover gasket' })).toBeVisible()

  await entry.getByRole('button', { name: 'Edit' }).click()
  const editDialog = page.getByRole('dialog')
  await editDialog.getByLabel('Hours').fill('2')
  await editDialog.getByLabel('Minutes').fill('15')
  await editDialog.getByLabel('What was done').fill('Pulled valve cover, cleaned mating surface')
  await editDialog.getByRole('button', { name: 'Save' }).click()
  await expect(editDialog).toBeHidden()

  const updatedEntry = workLogCard.locator('li', { hasText: 'Pulled valve cover, cleaned mating surface' })
  await expect(updatedEntry).toBeVisible()
  await expect(updatedEntry.getByText('2 h 15 min')).toBeVisible()
  await expect(timeLoggedMeta.locator('dd')).toHaveText('2 h 15 min')

  // Deleting the entry clears total time while keeping the photo on the project.
  await updatedEntry.getByRole('button', { name: 'Delete' }).first().click()
  const confirmDialog = page.getByRole('dialog')
  await expect(confirmDialog.getByText('Photos attached to this entry stay on the project.')).toBeVisible()
  await confirmDialog.getByRole('button', { name: 'Delete' }).click()
  await expect(confirmDialog).toBeHidden()

  await expect(workLogCard.getByText('No work log entries yet.')).toBeVisible()
  await expect(workLogCard.getByText('Pulled valve cover, cleaned mating surface')).toHaveCount(0)
  await expect(timeLoggedMeta.locator('dd')).toHaveText('—')
  await expect(galleryCard.getByText('gasket-check.png')).toBeVisible()
  await expect(galleryCard.locator('img[alt="gasket-check.png"]')).toBeVisible()
})
