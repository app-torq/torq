import { expect, test } from '@playwright/test'
import { apiPost, login } from './helpers'

function idFrom(url: string, pattern: RegExp): string {
  const m = pattern.exec(url)
  if (!m?.[1]) throw new Error(`no id in ${url}`)
  return m[1]
}

// #185: build storage (location, toolbox, drawer) and a tool in it through
// the UI, find it by size, filter lent tools, print the toolbox's labels,
// open the drawer on a phone and delete it: its label then says "not found"
// and the tool is kept without a place.
test('V50: tool inventory', async ({ page }) => {
  await login(page)
  await page.goto('/tools')

  // A location.
  await page.getByRole('button', { name: 'Add location' }).first().click()
  let dialog = page.getByRole('dialog')
  await dialog.getByLabel('Name').fill('Garage')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await page.getByRole('link', { name: 'Garage', exact: true }).click()
  await expect(page).toHaveURL(/\/tools\/locations\/\d+$/)

  // A toolbox of 2 columns × 3 rows.
  await page.getByRole('button', { name: 'Add unit' }).click()
  dialog = page.getByRole('dialog')
  await dialog.getByLabel('Name').fill('Red box')
  await dialog.getByLabel('Columns').fill('2')
  await dialog.getByLabel('Rows').fill('3')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await page.getByRole('link', { name: /Red box/ }).click()
  await expect(page).toHaveURL(/\/tools\/units\/\d+$/)
  const unitId = idFrom(page.url(), /\/tools\/units\/(\d+)$/)

  // A drawer on an empty cell of its grid.
  const grid = page.getByRole('group', { name: 'Red box' })
  await grid.getByRole('button', { name: 'Add compartment at column 1, row 1' }).click()
  dialog = page.getByRole('dialog')
  await dialog.getByLabel('Name').fill('Drawer 1')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await grid.getByRole('link', { name: /Drawer 1/ }).click()
  await expect(page).toHaveURL(/\/tools\/compartments\/\d+$/)
  const compartmentPath = new URL(page.url()).pathname

  // A metric socket in the drawer.
  await page.getByRole('button', { name: 'Add tool here' }).click()
  dialog = page.getByRole('dialog')
  await dialog.getByLabel('Name', { exact: true }).fill('10 mm socket')
  await dialog.getByLabel('Standard').selectOption({ label: 'Metric' })
  await dialog.getByLabel(/^Size/).first().fill('10')
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('link', { name: '10 mm socket' })).toBeVisible()

  // Found by its size, with its place.
  await page.goto('/tools')
  await page.getByRole('searchbox', { name: 'Search tools' }).fill('10 mm')
  const results = page.getByRole('list', { name: 'Search tools' })
  const socket = results.getByRole('listitem').filter({ hasText: '10 mm socket' })
  await expect(socket).toBeVisible()
  await expect(socket).toContainText(/Garage\s*›\s*Red box\s*›\s*Drawer 1/)

  // A ratchet (3/8 in) lent to Tom shows under Lent.
  await apiPost(page.request, '/tools', { name: '3/8 in ratchet', standard: 'sae', size_mm: 9.525, status: 'lent', status_person: 'Tom' })
  await page.getByRole('button', { name: 'Clear search' }).click()
  await page.getByRole('group', { name: 'Filter by status' }).getByRole('button', { name: 'Lent' }).click()
  const lent = page.getByRole('list', { name: 'Search tools' })
  await expect(lent.getByText('3/8 in ratchet')).toBeVisible()
  await expect(lent.getByText('Lent to Tom')).toBeVisible()
  await expect(lent.getByText('10 mm socket')).toHaveCount(0)

  // The toolbox's label sheet: the box and its drawer.
  await page.goto(`/tools/labels?unit=${unitId}`)
  const sheet = page.getByRole('list', { name: 'Labels' })
  await expect(sheet.getByRole('listitem', { name: 'Red box' })).toBeVisible()
  await expect(sheet.getByRole('listitem', { name: 'Drawer 1' })).toBeVisible()
  await expect(sheet.getByRole('img', { name: 'QR code for Drawer 1' })).toBeVisible()
  await expect(page.getByRole('checkbox', { name: 'Drawer 1' })).toBeChecked()

  // The drawer as scanned on a phone: breadcrumb and tool, no sideways scrolling.
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(compartmentPath)
  const crumbs = page.getByRole('navigation', { name: 'Breadcrumb' })
  await expect(crumbs.getByRole('link', { name: 'Red box' })).toBeVisible()
  await expect(page.getByRole('link', { name: '10 mm socket' })).toBeVisible()
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)

  // Deleted, its label opens "not found" and the socket is kept without a place.
  await page.getByRole('button', { name: 'Delete' }).click()
  dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: 'Delete' }).click()
  await expect(page).toHaveURL(new RegExp(`/tools/units/${unitId}$`))
  await page.goto(compartmentPath)
  await expect(page.getByRole('heading', { name: 'This storage no longer exists' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Go to Tools' })).toBeVisible()
  await page.goto('/tools?stored=false')
  await expect(page.getByRole('list', { name: 'Search tools' }).getByText('10 mm socket')).toBeVisible()
})
