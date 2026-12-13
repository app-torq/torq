import { expect, test } from '@playwright/test'
import { createVehicle, login } from './helpers'

// Three pages: text on 1 and 3, page 2 without text (a diagram).
const manual = new URL('./fixtures/library-manual.pdf', import.meta.url).pathname
const outlinedManual = new URL('./fixtures/library-outlined.pdf', import.meta.url).pathname

// Issue #170: upload a manual, find a page by its text, caption and bookmark a
// page without text, and find the caption from the garage search.
test('V48: reference library upload, page search, captions, bookmarks and garage search', async ({ page }) => {
  test.setTimeout(90_000) // indexing runs in the background
  await login(page)
  const vid = await createVehicle(page.request, 98000, 'Library test')

  // 1. Upload the manual for the vehicle and wait for the background indexing.
  await page.goto('/')
  await page.getByRole('link', { name: 'Library' }).first().click()
  await expect(page).toHaveURL(/\/library$/)
  const main = page.getByRole('main')
  await main.getByRole('button', { name: 'Upload PDF' }).click()
  const dialog = page.getByRole('dialog').filter({ hasText: 'Upload a PDF' })
  await dialog.getByLabel('PDF file').setInputFiles(manual)
  await expect(dialog.getByLabel('Title')).toHaveValue('library-manual')
  await dialog.getByLabel('Title').fill('W203 workshop manual V48')
  await dialog.getByLabel('Vehicle').selectOption(String(vid))
  await dialog.getByLabel('Note').fill('Brakes and electrics')
  await dialog.getByRole('button', { name: 'Upload' }).click()
  await expect(dialog).toHaveCount(0)

  const row = main.getByTestId('library-document').filter({ hasText: 'W203 workshop manual V48' })
  await expect(row).toContainText('Mercedes-Benz Library test')
  await expect(row.getByText('Ready', { exact: true })).toBeVisible({ timeout: 30_000 })
  await expect(row).toContainText('3 pages')

  // 2. The library search, limited to this document (#192), finds the page and opens the viewer on it.
  await main.getByRole('button', { name: 'All documents' }).click()
  const docFilter = page.getByRole('dialog').filter({ hasText: 'Search in documents' })
  await docFilter.getByRole('checkbox', { name: 'W203 workshop manual V48' }).check()
  await docFilter.getByRole('button', { name: 'Done' }).click()
  await expect(main.getByRole('list', { name: 'Searched documents' })).toContainText('W203 workshop manual V48')
  await main.getByRole('searchbox', { name: 'Search the library' }).fill('caliper')
  const hit = main.getByTestId('library-hit').filter({ hasText: 'W203 workshop manual V48' })
  await expect(hit).toContainText('Page 1')
  await expect(hit.locator('mark')).toHaveText(/caliper/i)
  await hit.click()
  await expect(page).toHaveURL(/\/library\/\d+\?page=1&q=caliper$/)
  await expect(page.getByRole('heading', { name: 'W203 workshop manual V48' })).toBeVisible()
  const reader = page.getByRole('region', { name: 'PDF reading area' })
  const firstPage = reader.getByRole('group', { name: 'Page 1', exact: true })
  await expect(firstPage.locator('canvas')).toBeVisible()
  const panel = page.getByRole('complementary', { name: 'Caption and bookmarks' })
  const panelToggle = panel.getByText('Caption and bookmarks', { exact: true })
  await expect(panel.getByRole('heading', { name: 'Caption for page 1' })).toBeHidden()
  await panelToggle.press('Enter')
  await expect(panel.getByRole('heading', { name: 'Caption for page 1' })).toBeVisible()
  await expect(panel.getByRole('heading', { name: 'Bookmarks' })).toBeVisible()
  const [panelBox, readerBox] = await Promise.all([panel.boundingBox(), reader.boundingBox()])
  expect(panelBox?.width).toBe(readerBox?.width)
  expect((panelBox?.y ?? 0) + (panelBox?.height ?? 0)).toBeLessThan(readerBox?.y ?? 0)
  await panelToggle.click()
  await expect(panel.getByRole('heading', { name: 'Bookmarks' })).toBeHidden()
  await expect(page.getByLabel('Page number')).toHaveValue('1')
  // The match is highlighted on the page's text layer (#191); clearing removes q.
  await expect(firstPage.locator('.textLayer mark').first()).toHaveText(/caliper/i)
  await expect(page.getByRole('button', { name: 'Document outline' })).toHaveCount(0)

  const canvas = firstPage.locator('canvas')
  const canvasWidth = () => canvas.evaluate((el) => el.getBoundingClientRect().width)
  // Fit to width at the start, then zoom without losing the text highlight.
  await expect.poll(canvasWidth).toBe(await reader.evaluate((el) => el.clientWidth))
  const fitWidth = await canvasWidth()
  await page.getByRole('button', { name: 'Zoom in' }).click()
  await expect.poll(canvasWidth).toBeGreaterThan(fitWidth)
  await expect.poll(() => reader.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true)
  await expect(firstPage.locator('.textLayer mark').first()).toHaveText(/caliper/i)
  await expect.poll(async () => {
    const textWidth = await firstPage.locator('.textLayer').evaluate((el) => el.getBoundingClientRect().width)
    return Math.abs(textWidth - await canvasWidth())
  }).toBeLessThanOrEqual(1)
  await page.getByRole('button', { name: 'Zoom out' }).click()
  await page.getByRole('button', { name: 'Zoom out' }).click()
  await expect.poll(canvasWidth).toBeLessThan(fitWidth)
  await page.getByRole('button', { name: /Fit to width/ }).click()
  await expect.poll(canvasWidth).toBe(fitWidth)

  await expect(page.getByTestId('library-highlight')).toContainText('Highlighting: caliper')
  await page.getByRole('button', { name: 'Clear highlighting' }).click()
  await expect(page).toHaveURL(/\?page=1$/)
  await expect(page.locator('.textLayer mark')).toHaveCount(0)

  // Scroll inside the viewer across page boundaries in both directions.
  const pageStride = await firstPage.evaluate((el) => {
    const next = el.nextElementSibling!
    return next.getBoundingClientRect().top - el.getBoundingClientRect().top
  })
  await reader.hover()
  await page.mouse.wheel(0, pageStride + 30)
  await expect(page.getByLabel('Page number')).toHaveValue('2')
  await expect(page).toHaveURL(/\?page=2$/)
  await expect(reader.getByRole('group', { name: 'Page 2', exact: true }).locator('canvas')).toBeInViewport()
  await page.mouse.wheel(0, pageStride)
  await expect(page.getByLabel('Page number')).toHaveValue('3')
  await page.mouse.wheel(0, -pageStride)
  await expect(page.getByLabel('Page number')).toHaveValue('2')

  await page.getByLabel('Page number').fill('3')
  await page.getByLabel('Page number').press('Enter')
  await expect(page).toHaveURL(/\?page=3$/)
  await expect(page.getByLabel('Page number')).toHaveValue('3')
  await page.getByRole('button', { name: 'Previous page' }).click()
  await expect(page).toHaveURL(/\?page=2$/)

  // 3. Page 2 has no text: caption and bookmark it.
  await expect(page.getByText("This page has no text, so the search can't find it.")).toBeVisible()
  await panelToggle.click()
  await expect(panel.getByRole('heading', { name: 'Caption for page 2' })).toBeVisible()
  await panel.getByRole('textbox', { name: 'Caption' }).fill('trailer socket wiring')
  await panel.getByRole('button', { name: 'Save' }).click()
  await expect(panel.getByRole('button', { name: 'Clear' })).toBeVisible()

  await panel.getByRole('button', { name: 'Bookmark this page' }).click()
  await panel.getByRole('textbox', { name: 'Bookmark label' }).fill('Rear lights')
  await panel.getByRole('button', { name: 'Add bookmark' }).click()
  const bookmark = panel.getByTestId('library-bookmark')
  await expect(bookmark).toHaveCount(1)
  await expect(bookmark).toContainText('Page 2')
  await expect(bookmark).toContainText('Rear lights')

  // The bookmark jumps back to its page from elsewhere in the document.
  await page.getByRole('button', { name: 'Next page' }).click()
  await expect(page).toHaveURL(/\?page=3$/)
  await bookmark.getByRole('button', { name: /Page 2/ }).click()
  await expect(page).toHaveURL(/\?page=2$/)

  // 4. The garage search finds the caption with the Library category.
  await page.goto('/search?q=trailer%20socket')
  await page.getByRole('group', { name: 'Category' }).getByRole('button', { name: 'Library' }).click()
  await expect(page).toHaveURL(/kinds=library/)
  const garageHit = page.getByRole('link', { name: /W203 workshop manual V48/ })
  await expect(garageHit).toBeVisible()
  await expect(garageHit).toContainText('Page 2')
  await expect(garageHit).toContainText('Caption')
  await garageHit.click()
  await expect(page).toHaveURL(/\/library\/\d+\?page=2&q=trailer\+socket$/)
  await expect(page.getByLabel('Page number')).toHaveValue('2')
  await expect(panel.getByRole('textbox', { name: 'Caption' })).toBeHidden()
  await panelToggle.click()
  await expect(panel.getByRole('textbox', { name: 'Caption' })).toHaveValue('trailer socket wiring')
})

test('V48: the PDF outline jumps to direct and named chapter destinations', async ({ page }) => {
  await login(page)
  await page.goto('/library')
  await page.getByRole('button', { name: 'Upload PDF' }).click()
  const dialog = page.getByRole('dialog').filter({ hasText: 'Upload a PDF' })
  await dialog.getByLabel('PDF file').setInputFiles(outlinedManual)
  await dialog.getByRole('button', { name: 'Upload' }).click()
  await page.getByRole('link', { name: 'library-outlined' }).click()

  const toggle = page.getByRole('button', { name: 'Document outline' })
  const outline = page.getByRole('navigation', { name: 'Document outline' })
  await expect(outline).toBeVisible()
  const reader = page.getByRole('region', { name: 'PDF reading area' })
  const readerWidth = await reader.evaluate((el) => el.clientWidth)
  await toggle.click()
  await expect(outline).toHaveCount(0)
  await expect.poll(() => reader.evaluate((el) => el.clientWidth)).toBeGreaterThan(readerWidth)
  await toggle.click()
  await outline.getByRole('button', { name: 'Brake fluid' }).click()
  await expect(page).toHaveURL(/\?page=3$/)
  await outline.getByRole('button', { name: 'Brake service' }).click()
  await expect(page.getByLabel('Page number')).toHaveValue('1')

  await page.setViewportSize({ width: 375, height: 812 })
  await page.reload()
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await page.getByRole('button', { name: 'Zoom out' }).click()
  await page.getByRole('button', { name: 'Zoom out' }).click()
  await toggle.click()
  await outline.getByRole('button', { name: 'Brake fluid' }).click()
  await expect(page.getByLabel('Page number')).toHaveValue('3')
  await expect(outline).toHaveCount(0)
  await expect(reader.getByRole('group', { name: 'Page 3', exact: true }).locator('canvas')).toBeInViewport()
})
