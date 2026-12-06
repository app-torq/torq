import { expect, test } from '@playwright/test'
import { apiPost, login } from './helpers'

// Service item defaults (issue #102): parts from the plan and "Same as last time".
test('V44: plan parts fill new service items, same as last time copies the last entry', async ({ page }) => {
  await login(page)
  const { vehicle: car } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'BMW', model: '320d', fuel_type: 'diesel', current_odometer_km: 98000,
  })

  // Parts in the plan survive a reload.
  await page.goto(`/vehicles/${String(car.id)}/reminders`)
  await page.getByRole('link', { name: 'Edit plan' }).click()
  await page.getByLabel('Category to add').selectOption({ label: 'Engine Oil & Filter' })
  await page.getByRole('button', { name: 'Add category' }).click()
  const row = page.locator('li').filter({ hasText: 'Engine Oil & Filter' }).last()
  await row.getByRole('textbox', { name: /^Every \(distance\)/ }).fill('15000')
  await row.getByRole('textbox', { name: /^Brand/ }).fill('Castrol EDGE')
  await row.getByRole('textbox', { name: /^Specification used/ }).fill('5W-30 LL04')
  await row.getByRole('combobox', { name: /^Unit/ }).selectOption('L')
  await row.getByRole('textbox', { name: /^Quantity/ }).fill('5.2')
  await row.getByRole('textbox', { name: /^Aftermarket part number/ }).fill('MANN HU 816 x')
  await page.getByRole('button', { name: 'Save plan' }).click()
  await expect(page.getByRole('button', { name: 'Save plan' })).toBeDisabled()
  await page.reload()
  const saved = page.locator('li').filter({ hasText: 'Engine Oil & Filter' }).last()
  await expect(saved.getByRole('textbox', { name: /^Brand/ })).toHaveValue('Castrol EDGE')
  await expect(saved.getByRole('textbox', { name: /^Specification used/ })).toHaveValue('5W-30 LL04')
  await expect(saved.getByRole('textbox', { name: /^Quantity/ })).toHaveValue('5.2')
  await expect(saved.getByRole('textbox', { name: /^Aftermarket part number/ })).toHaveValue('MANN HU 816 x')

  // A new entry takes the plan's parts; Undo clears them again.
  await page.goto(`/service/new?vehicle=${String(car.id)}`)
  const first = page.locator('fieldset').first()
  await first.getByRole('combobox', { name: /^Category/ }).selectOption({ label: 'Engine Oil & Filter' })
  await expect(first.getByText('Filled in from the service plan')).toBeVisible()
  await expect(first.getByRole('textbox', { name: /^Brand/ })).toHaveValue('Castrol EDGE')
  await expect(first.getByRole('textbox', { name: /^Specification used/ })).toHaveValue('5W-30 LL04')
  await expect(first.getByRole('textbox', { name: /^Quantity/ })).toHaveValue('5.2')
  await expect(first.getByRole('textbox', { name: /^Aftermarket part number/ })).toHaveValue('MANN HU 816 x')
  await first.getByRole('button', { name: 'Undo' }).click()
  await expect(first.getByRole('textbox', { name: /^Brand/ })).toHaveValue('')
  await expect(first.getByText('Filled in from the service plan')).toHaveCount(0)
  // Choosing the category again fills it again.
  await first.getByRole('combobox', { name: /^Category/ }).selectOption({ label: 'Coolant' })
  await first.getByRole('combobox', { name: /^Category/ }).selectOption({ label: 'Engine Oil & Filter' })
  await expect(first.getByRole('textbox', { name: /^Brand/ })).toHaveValue('Castrol EDGE')

  // A second item without plan parts.
  await page.getByRole('button', { name: 'Add item' }).click()
  const second = page.locator('fieldset').nth(1)
  await second.getByRole('combobox', { name: /^Category/ }).selectOption({ label: 'Brake Fluid' })
  await expect(second.getByText('Filled in from the service plan')).toHaveCount(0)
  await second.getByRole('textbox', { name: /^Brand/ }).fill('ATE SL.6')
  await page.getByRole('textbox', { name: /^Odometer/ }).fill('98500')
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(page).toHaveURL(/\/service\/\d+$/)
  await expect(page.getByText('Castrol EDGE')).toBeVisible()
  await expect(page.getByText('5.2 L')).toBeVisible()
  await expect(page.getByText('ATE SL.6')).toBeVisible()

  // The next entry offers the last brake fluid; using it fills no cost.
  await page.goto(`/service/new?vehicle=${String(car.id)}`)
  const item = page.locator('fieldset').first()
  await item.getByRole('combobox', { name: /^Category/ }).selectOption({ label: 'Brake Fluid' })
  const same = item.getByRole('button', { name: /^Same as last time.*ATE SL\.6/ })
  await expect(same).toBeVisible()
  await expect(item.getByText('Filled in from the service plan')).toHaveCount(0)
  await same.click()
  await expect(item.getByRole('textbox', { name: /^Brand/ })).toHaveValue('ATE SL.6')
  await expect(item.getByRole('textbox', { name: /^Cost/ }).first()).toHaveValue('')
})
