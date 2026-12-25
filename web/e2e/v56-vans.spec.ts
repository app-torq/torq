import { expect, test, type Page } from '@playwright/test'
import { login } from './helpers'

/** Types into a catalog combobox and picks the option with exactly this name (years may follow). */
async function pick(page: Page, label: string, text: string, option: string) {
  await page.getByRole('combobox', { name: label }).fill(text)
  const opt = page.getByRole('option', { name: new RegExp(`^${option}( \\(.*\\))?$`) }).first()
  await expect(opt).toBeVisible()
  await opt.click()
}

// #259: vans have their own type, catalog versions and damage map outline.
test('V56: a van from the catalog, its damage map and categories', async ({ page }) => {
  await login(page)
  const pref = await page.request.patch('/api/v1/me/preferences', {
    data: { locale: 'en', number_format: 'point', distance_unit: 'km', power_unit: 'kw', displacement_unit: 'cc' },
    headers: { 'X-Torq-Request': '1' },
  })
  expect(pref.ok()).toBeTruthy()

  // Make → Model → Version on the form; the versions name their fuel type.
  await page.goto('/vehicles/new')
  await page.getByLabel('Vehicle type').selectOption('van')
  await pick(page, 'Make', 'fiat', 'Fiat')
  await pick(page, 'Model', 'ducato', 'Ducato')
  await page.getByRole('combobox', { name: 'Version' }).click()
  const version = page.getByRole('option', { name: /cm³\s*·\s*\d+\s*kW\s*·\s*Diesel/ }).first()
  await expect(version).toBeVisible()
  const power = /(\d+)\s*kW/.exec(await version.innerText())?.[1]
  if (!power) throw new Error('no Ducato version with power data')
  await version.click()
  await expect(page.getByRole('textbox', { name: /^Power/ })).toHaveValue(power)
  await expect(page.getByLabel('Fuel type')).toHaveValue('diesel')
  await page.getByLabel('Current odometer').fill('90000')
  await page.getByRole('button', { name: 'Save' }).click()

  await expect(page.getByRole('heading', { name: 'Fiat Ducato' })).toBeVisible()
  await expect(page.getByText('Van', { exact: true })).toBeVisible()
  const id = /\/vehicles\/(\d+)/.exec(page.url())?.[1]
  if (!id) throw new Error(`no vehicle id in ${page.url()}`)

  // The van's own outline, with the sliding door on the right side only.
  await page.goto(`/vehicles/${id}/condition/damage-map`)
  await expect(page.locator('[data-outline="van-top"]')).toBeAttached()
  const views = page.getByRole('radiogroup', { name: 'View' })
  await views.getByRole('radio', { name: /^Right side/ }).click()
  await expect(page.locator('[data-outline="van-right"] [data-part="sliding-door"]')).toBeAttached()
  await views.getByRole('radio', { name: /^Left side/ }).click()
  await expect(page.locator('[data-outline="van-left"]')).toBeAttached()
  await expect(page.locator('[data-part="sliding-door"]')).toHaveCount(0)

  // Car categories apply to vans, motorcycle ones don't.
  await page.goto(`/service/new?vehicle=${id}`)
  const category = page.getByLabel('Category').first()
  await expect(category.locator('option', { hasText: 'Cabin Filter' })).toHaveCount(1)
  await expect(category.locator('option', { hasText: 'Chain: Clean, Lube, Adjust' })).toHaveCount(0)
})
