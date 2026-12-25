import { expect, test, type Page } from '@playwright/test'
import { login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

async function overflow(page: Page): Promise<number> {
  return page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
}

// #255: references and a unit converter next to the documents in the library.
test('V58: quick references and unit converter in the library', async ({ page }) => {
  await login(page)
  const pref = await page.request.patch('/api/v1/me/preferences', { data: { locale: 'en', number_format: 'point' }, headers })
  expect(pref.ok()).toBeTruthy()

  await page.goto('/library')
  const tabs = page.getByRole('navigation', { name: 'Library sections' })
  await tabs.getByRole('link', { name: 'References' }).click()
  await expect(page).toHaveURL(/\/library\/references$/)

  // Rotation: the pattern follows the driven wheels and the tread.
  await expect(page.getByRole('heading', { name: 'Forward cross' })).toBeVisible()
  await page.getByRole('button', { name: 'RWD' }).click()
  await expect(page.getByRole('heading', { name: 'Rearward cross' })).toBeVisible()
  await expect(page.getByText('From front left to rear right')).toBeVisible()
  await page.getByRole('button', { name: 'Directional', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Front to back' })).toBeVisible()

  await page.getByRole('button', { name: 'Sockets' }).click()
  await expect(page).toHaveURL(/topic=sockets/)
  await page.getByRole('button', { name: 'Metric' }).click()
  await expect(page.getByRole('row', { name: 'M10 16 17 14' })).toBeVisible()
  await page.getByRole('button', { name: 'Inch' }).click()
  await expect(page.getByRole('row', { name: '7/16″ 5/8″ 11/16″' })).toBeVisible()

  await page.getByRole('button', { name: 'Hex keys' }).click()
  await page.getByRole('button', { name: 'Metric' }).click()
  await expect(page.getByRole('row', { name: 'M8 6 5 5 4' })).toBeVisible()

  await page.getByRole('button', { name: 'Tyre sidewall' }).click()
  await page.getByLabel('Tyre size').fill('205/55 R16 91V')
  await expect(page.getByText('615 kg (1,356 lb)')).toBeVisible()
  await expect(page.getByText('240 km/h (149 mph)')).toBeVisible()
  await page.getByLabel('DOT code').fill('2319')
  await expect(page.getByText('Made in week 23 of 2019')).toBeVisible()

  // Converter: units follow the type, which is kept in the URL.
  await tabs.getByRole('link', { name: 'Converter' }).click()
  await page.getByLabel('From').selectOption({ label: 'Nm' })
  await page.getByLabel('Value').fill('100')
  await expect(page.getByRole('status', { name: 'Result' })).toHaveText('73.756 lb-ft')
  await page.getByRole('button', { name: 'Temperature' }).click()
  await page.getByLabel('From').selectOption({ label: '°C' })
  await page.getByLabel('Value').fill('-40')
  await expect(page.getByRole('status', { name: 'Result' })).toHaveText('-40 °F')
  await page.reload()
  await expect(page.getByRole('button', { name: 'Temperature' })).toHaveAttribute('aria-pressed', 'true')

  await page.setViewportSize({ width: 360, height: 740 })
  for (const path of ['/library', '/library/converter?type=volume', ...['rotation', 'sockets', 'hexkeys', 'sidewall'].map((x) => `/library/references?topic=${x}`)]) {
    await page.goto(path)
    await expect(tabs).toBeVisible()
    expect(await overflow(page), `${path} scrolls sideways`).toBeLessThanOrEqual(0)
  }
})
