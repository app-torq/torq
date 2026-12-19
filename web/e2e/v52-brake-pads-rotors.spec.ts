import { expect, test } from '@playwright/test'
import { apiPost, login } from './helpers'

// Brake pads and rotors as separate categories (issue #211): rotors bring a pads
// item for their axle, and "Same as last time" keeps the two apart.
test('V52: brake rotors add pads for the same axle, same as last time per category', async ({ page }) => {
  await login(page)
  const { vehicle: car } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'Audi', model: 'A4', fuel_type: 'petrol', current_odometer_km: 120000,
  })

  await page.goto(`/service/new?vehicle=${String(car.id)}`)
  const rotors = page.locator('fieldset').first()
  await rotors.getByRole('combobox', { name: /^Category/ }).selectOption({ label: 'Brake Rotors' })
  await rotors.getByRole('combobox', { name: /^Axle/ }).selectOption('front')
  const pads = page.locator('fieldset').nth(1)
  await expect(pads.getByRole('combobox', { name: /^Category/ }).locator('option:checked')).toHaveText('Brake Pads')
  await expect(pads.getByRole('combobox', { name: /^Axle/ })).toHaveValue('front')
  await rotors.getByRole('textbox', { name: /^Brand/ }).fill('Zimmermann')
  await pads.getByRole('textbox', { name: /^Brand/ }).fill('Textar')
  await page.getByRole('textbox', { name: /^Odometer/ }).fill('120500')
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(page).toHaveURL(/\/service\/\d+$/)
  await expect(page.getByText('Zimmermann')).toBeVisible()
  await expect(page.getByText('Textar')).toBeVisible()

  // The next entry offers each category's own parts for the front axle.
  await page.goto(`/service/new?vehicle=${String(car.id)}`)
  const item = page.locator('fieldset').first()
  await item.getByRole('combobox', { name: /^Category/ }).selectOption({ label: 'Brake Pads' })
  await item.getByRole('combobox', { name: /^Axle/ }).selectOption('front')
  await expect(item.getByRole('button', { name: /^Same as last time.*Textar/ })).toBeVisible()
  await item.getByRole('combobox', { name: /^Category/ }).selectOption({ label: 'Brake Rotors' })
  await item.getByRole('combobox', { name: /^Axle/ }).selectOption('front')
  const same = item.getByRole('button', { name: /^Same as last time.*Zimmermann/ })
  await expect(same).toBeVisible()
  await same.click()
  await expect(item.getByRole('textbox', { name: /^Brand/ })).toHaveValue('Zimmermann')
})
