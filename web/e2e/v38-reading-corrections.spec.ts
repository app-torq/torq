import { expect, test } from '@playwright/test'
import { apiPost, createVehicle, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

async function markCorrections(request: import('@playwright/test').APIRequestContext, on: boolean) {
  const res = await request.patch('/api/v1/settings/instance', { data: { mark_reading_corrections: on }, headers })
  expect(res.ok(), await res.text()).toBeTruthy()
}

// Issue #80: a typo in a manual odometer update is corrected and a wrong
// reading deleted; an administrator can show the trail.
test('V38: correct and delete odometer readings', async ({ page }) => {
  await login(page)
  const id = await createVehicle(page.request, 150000, 'Correction test')
  await apiPost(page.request, `/vehicles/${String(id)}/odometer`, { odometer_km: 1520300, confirm_large_jump: true })
  await page.goto(`/vehicles/${String(id)}`)

  const history = page.locator('table').filter({ hasText: 'Manual update' })
  const typoRow = history.getByRole('row').filter({ hasText: '1,520,300 km' })
  await typoRow.getByRole('button', { name: 'Correct reading' }).click()
  const value = page.getByRole('dialog').getByLabel('Value')
  await value.fill('152030')
  await page.getByRole('dialog').getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('heading', { name: 'Lower the current reading?' })).toBeVisible()
  await page.getByRole('dialog').getByRole('button', { name: 'Confirm' }).click()
  await expect(history.getByRole('cell', { name: '152,030 km' })).toBeVisible()
  await expect(page.getByText('152,030 km').first()).toBeVisible()

  // Delete it: the initial reading is the current one again.
  await history.getByRole('row').filter({ hasText: '152,030 km' }).getByRole('button', { name: 'Delete reading' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Delete reading' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Confirm' }).click()
  await expect(history.getByRole('cell', { name: '152,030 km' })).toHaveCount(0)

  // The last reading stays.
  const initialRow = page.getByRole('row').filter({ hasText: 'Initial' })
  await initialRow.getByRole('button', { name: 'Delete reading' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Delete reading' }).click()
  await expect(page.getByText('A vehicle keeps at least one reading. Correct it instead.')).toBeVisible()
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click()

  // With marking on, the trail shows: the corrected original and the deleted row.
  await markCorrections(page.request, true)
  try {
    await page.reload()
    await expect(page.getByText('Corrected, was 1,520,300 km', { exact: false })).toBeVisible()
    await expect(page.getByText('Deleted', { exact: true })).toBeVisible()
  } finally {
    await markCorrections(page.request, false)
  }
})
