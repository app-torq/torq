import { readFileSync } from 'node:fs'
import { createServer, request as httpRequest } from 'node:http'
import type { AddressInfo } from 'node:net'
import { expect, test, type Page } from '@playwright/test'
import { apiPost, createVehicle, login } from './helpers'

const headers = { 'X-Torq-Request': '1' }

/** Loads torq until its service worker controls the page. */
async function withWorker(page: Page) {
  await page.goto('/')
  await page.waitForFunction(() => navigator.serviceWorker.controller !== null)
}

// Quickstart (specs/004-installable-pwa): torq is installable as a web app.
test('V18a: manifest, icons and Apple meta tags make torq installable', async ({ page, request }) => {
  await page.goto('/')
  await expect(page.locator('link[rel="manifest"]')).toHaveAttribute('href', '/manifest.webmanifest')
  const tags: [string, string][] = [
    ['apple-mobile-web-app-capable', 'yes'],
    ['mobile-web-app-capable', 'yes'],
    ['apple-mobile-web-app-status-bar-style', 'black'],
    ['apple-mobile-web-app-title', 'torq'],
  ]
  for (const [name, content] of tags) {
    await expect(page.locator(`meta[name="${name}"]`)).toHaveAttribute('content', content)
  }

  const res = await request.get('/manifest.webmanifest')
  expect(res.headers()['content-type']).toBe('application/manifest+json')
  const manifest = (await res.json()) as { name: string; display: string; start_url: string; icons: { src: string; purpose: string }[] }
  expect(manifest).toMatchObject({ name: 'torq', display: 'standalone', start_url: '/' })
  expect(manifest.icons).toHaveLength(3)
  expect(manifest.icons.filter((i) => i.purpose === 'maskable')).toHaveLength(1)
  for (const icon of manifest.icons) {
    const r = await request.get(icon.src)
    expect(r.status(), icon.src).toBe(200)
    expect(r.headers()['content-type']).toBe('image/png')
  }
})

test('V18b–c: the worker keeps only the app shell, never data', async ({ page }) => {
  await login(page)
  await withWorker(page)

  // Real use: a vehicle, a service entry with a photo, the photo itself and an export.
  const vid = await createVehicle(page.request, 120000, 'PWA Test')
  const { service_log: log } = await apiPost<{ service_log: { id: number } }>(page.request, '/service-logs', {
    vehicle_id: vid, service_date: '2026-11-01', odometer_km: 120500, items: [{ category_id: 1, cost_cents: 4500 }],
  })
  const photo = readFileSync(new URL('../public/icons/icon-192.png', import.meta.url))
  const up = await page.request.post(`/api/v1/service-logs/${String(log.id)}/attachments`, {
    headers, multipart: { file: { name: 'photo.png', mimeType: 'image/png', buffer: photo } },
  })
  expect(up.ok(), await up.text()).toBeTruthy()
  const { attachment } = (await up.json()) as { attachment: { url: string } }
  await page.goto(`/vehicles/${String(vid)}`)
  await expect(page.getByRole('heading', { name: /PWA Test/ })).toBeVisible()
  const urls: [string, string] = [attachment.url, `/api/v1/vehicles/${String(vid)}/history?format=csv`]
  await page.evaluate(async ([photoUrl, exportUrl]) => {
    await fetch(photoUrl)
    await fetch(exportUrl)
  }, urls)
  await page.goto(attachment.url)
  // A public share page (#38) loads its record from /api/ too.
  const { share } = (await (await page.request.put(`/api/v1/vehicles/${String(vid)}/share`, { headers, data: {} })).json()) as { share: { path: string } }
  await page.goto(share.path)
  await expect(page.getByRole('heading', { name: /PWA Test/ })).toBeVisible()

  await page.goto('/')
  const cached = await page.evaluate(async () => {
    const urls: string[] = []
    for (const name of await caches.keys()) {
      for (const req of await (await caches.open(name)).keys()) urls.push(new URL(req.url).pathname)
    }
    return urls
  })
  expect(cached.length).toBeGreaterThan(0)
  for (const path of cached) {
    expect(path, 'only shell files may be cached').toMatch(/^\/(index\.html|manifest\.webmanifest|favicon\.svg|apple-touch-icon\.png|icons\/[\w-]+\.png|assets\/[\w.-]+)$/)
  }
})

test('V18d: an unreachable server shows the offline screen, and Try again recovers', async ({ page, context }) => {
  await login(page)
  await withWorker(page)
  await context.setOffline(true)
  await page.reload()
  await expect(page.getByRole('heading', { name: "Can't reach your torq server" })).toBeVisible()
  await context.setOffline(false)
  await page.getByRole('button', { name: 'Try again' }).click()
  await expect(page.getByRole('link', { name: 'Dashboard' }).first()).toBeVisible()
})

/**
 * Passes everything on to torq. After upgrade() it serves a different service
 * worker, as a new release does, and holds back the shell download that
 * worker starts until finishDownload().
 */
async function upgradeProxy(target: string) {
  const { hostname, port } = new URL(target)
  let upgraded = false
  let finishDownload = () => {}
  const download = new Promise<void>((resolve) => { finishDownload = resolve })
  const server = createServer((req, res) => {
    const forward = () => {
      const up = httpRequest({ hostname, port, path: req.url, method: req.method, headers: req.headers }, (r) => {
        const changed = upgraded && req.url === '/sw.js'
        const responseHeaders = { ...r.headers }
        if (changed) delete responseHeaders['content-length']
        res.writeHead(r.statusCode ?? 502, responseHeaders)
        r.on('data', (chunk) => res.write(chunk))
        r.on('end', () => res.end(changed ? '\n// next release\n' : undefined))
      })
      up.on('error', () => { res.destroy() })
      req.pipe(up)
    }
    if (upgraded && req.url === '/index.html') void download.then(forward)
    else forward()
  })
  await new Promise<void>((resolve) => { server.listen(0, '127.0.0.1', resolve) })
  return {
    url: `http://127.0.0.1:${String((server.address() as AddressInfo).port)}`,
    upgrade: () => { upgraded = true },
    finishDownload,
    close: () => { server.closeAllConnections(); server.close() },
  }
}

// #261: the update check ran while the new version was still downloading.
test('V18e: a server upgrade is offered once its download finishes', async ({ browser, baseURL }) => {
  const proxy = await upgradeProxy(baseURL ?? '')
  const context = await browser.newContext({ baseURL: proxy.url })
  try {
    const page = await context.newPage()
    await login(page)
    await withWorker(page)
    const banner = page.getByRole('button', { name: 'Reload now' })
    await expect(page.getByRole('link', { name: 'Dashboard' }).first()).toBeVisible()
    await expect(banner).toHaveCount(0)

    proxy.upgrade()
    await page.reload()
    await page.waitForFunction(async () => (await navigator.serviceWorker.getRegistration())?.installing != null)
    // The check that runs at start has finished by the time the page is idle.
    await expect(page.getByRole('link', { name: 'Dashboard' }).first()).toBeVisible()
    await page.waitForTimeout(1000)
    await expect(banner).toHaveCount(0)

    proxy.finishDownload()
    await expect(banner).toBeVisible()
    await Promise.all([page.waitForEvent('load'), banner.click()])
    await expect(page.getByRole('link', { name: 'Dashboard' }).first()).toBeVisible()
    await expect(banner).toHaveCount(0)
  } finally {
    await context.close()
    proxy.close()
  }
})
