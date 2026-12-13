import { expect, test } from '@playwright/test'
import { createVehicle, login } from './helpers'

// Three pages: text on 1 and 3, page 2 without text (a diagram).
const manual = new URL('./fixtures/library-manual.pdf', import.meta.url).pathname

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
  // #root: the text layer's pdf.js adds a hidden measuring canvas to <body>.
  await expect(page.locator('#root canvas')).toBeVisible()
  await expect(page.getByLabel('Page number')).toHaveValue('1')
  // The match is highlighted on the page's text layer (#191); clearing removes q.
  await expect(page.locator('.textLayer mark').first()).toHaveText(/caliper/i)
  await expect(page.getByTestId('library-highlight')).toContainText('Highlighting: caliper')
  await page.getByRole('button', { name: 'Clear highlighting' }).click()
  await expect(page).toHaveURL(/\?page=1$/)
  await expect(page.locator('.textLayer mark')).toHaveCount(0)

  const pageList = page.getByRole('navigation', { name: 'Pages' })
  await pageList.getByRole('button', { name: /Page 3/ }).click()
  await expect(page).toHaveURL(/\?page=3$/)
  await expect(page.getByLabel('Page number')).toHaveValue('3')
  await page.getByRole('button', { name: 'Previous page' }).click()
  await expect(page).toHaveURL(/\?page=2$/)

  // 3. Page 2 has no text: caption and bookmark it.
  await expect(page.getByText("This page has no text, so the search can't find it.")).toBeVisible()
  const panel = page.getByRole('complementary', { name: 'Caption and bookmarks' })
  await expect(panel.getByRole('heading', { name: 'Caption for page 2' })).toBeVisible()
  await panel.getByRole('textbox', { name: 'Caption' }).fill('trailer socket wiring')
  await panel.getByRole('button', { name: 'Save' }).click()
  await expect(pageList.getByRole('button', { name: /Page 2/ }).getByLabel('Has a caption')).toBeVisible()

  await panel.getByRole('button', { name: 'Bookmark this page' }).click()
  await panel.getByRole('textbox', { name: 'Bookmark label' }).fill('Rear lights')
  await panel.getByRole('button', { name: 'Add bookmark' }).click()
  const bookmark = panel.getByTestId('library-bookmark')
  await expect(bookmark).toHaveCount(1)
  await expect(bookmark).toContainText('Page 2')
  await expect(bookmark).toContainText('Rear lights')
  await expect(pageList.getByRole('button', { name: /Page 2/ }).getByLabel('Bookmarked')).toBeVisible()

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
  await expect(page.getByRole('complementary', { name: 'Caption and bookmarks' }).getByRole('textbox', { name: 'Caption' })).toHaveValue('trailer socket wiring')
})
