import { expect, test } from '@playwright/test'
import { apiPost, login } from './helpers'

interface Category {
  id: number
  builtin_key: string | null
}

const headers = { 'X-Torq-Request': '1' }
const password = 'workshop-manual-1'

// Issue #101: whole-garage search across Quick Action Palette and Search Page,
// part-number normalization, fault-code search with filters, and vehicle-scoped RBAC isolation.
test('V43: garage search, part-number normalization, fault codes, and restricted user isolation', async ({ page, browser }) => {
  await login(page)

  const { vehicle: vehicleA } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'SearchMake',
    model: 'Alpha43',
    chassis_code: '43A',
    model_year: 2010,
    engine_code: 'ENG43A',
    current_odometer_km: 120000,
  })
  const { vehicle: vehicleB } = await apiPost<{ vehicle: { id: number } }>(page.request, '/vehicles', {
    make: 'SearchMake',
    model: 'Secret43',
    chassis_code: '43B',
    model_year: 2012,
    engine_code: 'ENG43B',
    current_odometer_km: 88000,
  })

  const cats = ((await (await page.request.get('/api/v1/service-categories')).json()) as { items: Category[] }).items
  const brakesCat = cats.find((c) => c.builtin_key === 'brake_pads_rotors')?.id ?? cats.find((c) => c.builtin_key === 'engine_oil')?.id
  expect(brakesCat).toBeTruthy()

  const { service_log: svcA } = await apiPost<{ service_log: { id: number } }>(page.request, '/service-logs', {
    vehicle_id: vehicleA.id,
    service_date: '2026-10-15',
    odometer_km: 121000,
    notes: 'Front brake pads V43',
    items: [{ category_id: brakesCat, brand: 'ATE', oem_part_number: '1K0-698-151', cost_cents: 6500 }],
  })

  const { repair: repairA } = await apiPost<{ repair: { id: number } }>(page.request, '/repairs', {
    vehicle_id: vehicleA.id,
    title: 'Vacuum leak check V43',
    symptom: 'Lean fuel trim on bank 1',
    fault_codes: ['P0171'],
  })

  await apiPost(page.request, '/service-logs', {
    vehicle_id: vehicleB.id,
    service_date: '2026-10-20',
    odometer_km: 88500,
    notes: 'Confidential brake work 999-SECRET-42',
    items: [{ category_id: brakesCat, brand: 'SecretBrand', oem_part_number: '999-SECRET-42', cost_cents: 5000 }],
  })

  // 1. Normalized part number in Quick Action Palette.
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Quick actions' }).first()).toBeVisible()
  await page.keyboard.press('Control+k')

  const palette = page.getByRole('dialog')
  await expect(palette).toBeVisible()
  const paletteInput = palette.getByRole('textbox', { name: 'Search garage or type an action…' })
  await expect(paletteInput).toBeFocused()
  await paletteInput.fill('1K0 698 151')

  const serviceGroup = palette.getByRole('group', { name: 'Service entries' })
  const hitOption = serviceGroup.getByRole('option').filter({ hasText: 'SearchMake Alpha43' })
  await expect(hitOption).toBeVisible()
  await expect(hitOption.locator('mark')).toHaveText('1K0-698-151')

  await hitOption.getByRole('button').click()
  await expect(page).toHaveURL(new RegExp(`/service/${String(svcA.id)}$`))
  await expect(page.getByText('1K0-698-151')).toBeVisible()

  // 2. Fault code in Search Page + filters.
  await page.goto('/search?q=P0171')
  const repairLink = page.getByRole('link', { name: /Vacuum leak check V43/ })
  await expect(repairLink).toBeVisible()
  await expect(repairLink.locator('mark')).toHaveText('P0171')

  await page.getByRole('group', { name: 'Category' }).getByRole('button', { name: 'Repair projects' }).click()
  await expect(page).toHaveURL(/kinds=project/)
  await expect(repairLink).toBeVisible()

  await page.getByRole('main').getByLabel('Vehicle', { exact: true }).selectOption(String(vehicleA.id))
  await expect(page).toHaveURL(new RegExp(`vehicle_id=${String(vehicleA.id)}`))
  await expect(repairLink).toBeVisible()

  await repairLink.click()
  await expect(page).toHaveURL(new RegExp(`/repairs/${String(repairA.id)}$`))
  await expect(page.getByRole('heading', { name: 'Vacuum leak check V43' })).toBeVisible()

  // 3. Restricted user isolation (Vehicle A assigned, Vehicle B hidden).
  const { role } = await apiPost<{ role: { id: number } }>(page.request, '/roles', {
    name: 'Search Restricted 43',
    all_vehicles: false,
    permissions: ['service_logs.view', 'repairs.view', 'accessories.view', 'notes.view', 'vehicle_ids.view'],
  })
  const { user: restricted } = await apiPost<{ user: { id: number } }>(page.request, '/users', {
    username: 'searchuser43',
    display_name: 'Search User 43',
    password,
    role_id: role.id,
  })
  const put = await page.request.put(`/api/v1/users/${String(restricted.id)}/vehicle-access`, {
    data: { items: [{ vehicle_id: vehicleA.id, level: 'view' }] },
    headers,
  })
  expect(put.ok()).toBeTruthy()

  const ctx = await browser.newContext({ locale: 'en-US' })
  const restrictedPage = await ctx.newPage()
  const loginRes = await restrictedPage.request.post('/api/v1/auth/login', {
    data: { username: 'searchuser43', password },
    headers,
  })
  expect(loginRes.ok()).toBeTruthy()

  await restrictedPage.goto('/search?q=999-SECRET-42')
  await expect(restrictedPage.getByText('No matching records found.')).toBeVisible()

  await restrictedPage.goto('/search?q=P0171')
  await expect(restrictedPage.getByRole('link', { name: /Vacuum leak check V43/ })).toBeVisible()
  await ctx.close()
})
