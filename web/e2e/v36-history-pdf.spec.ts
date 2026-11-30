import { readFile } from 'node:fs/promises'
import { expect, test, type Download } from '@playwright/test'
import { createVehicle, login } from './helpers'
import { headers, off, smtpSink } from './mail'

async function pdfOf(download: Download): Promise<string> {
  const path = await download.path()
  return (await readFile(path)).subarray(0, 8).toString('latin1')
}

// #62: the history as a PDF from the history page, from a public link, and
// by email to the reader's own confirmed address.
test('V36: history as PDF', async ({ page, browser }) => {
  await login(page)
  const vehicleId = await createVehicle(page.request, 1000, 'V36-Golf')
  let userId = 0
  let sink: Awaited<ReturnType<typeof smtpSink>> | null = null
  try {
    // Download from the history page.
    await page.goto(`/vehicles/${String(vehicleId)}/history/print`)
    await expect(page.getByRole('heading', { name: 'Mercedes-Benz V36-Golf' })).toBeVisible()
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByRole('link', { name: 'Download PDF' }).click()])
    expect(download.suggestedFilename()).toMatch(/^torq-mercedes-benz-v36-golf-\d{4}-\d{2}-\d{2}\.pdf$/)
    expect(await pdfOf(download)).toMatch(/^%PDF-1\.7/)

    // From a public link, signed out.
    const share = await page.request.put(`/api/v1/vehicles/${String(vehicleId)}/share`, { data: {}, headers })
    expect(share.ok(), await share.text()).toBeTruthy()
    const { share: { path } } = (await share.json()) as { share: { path: string } }
    const visitor = await browser.newPage()
    await visitor.goto(path)
    await expect(visitor.getByRole('heading', { name: 'Mercedes-Benz V36-Golf' })).toBeVisible()
    const [pub] = await Promise.all([visitor.waitForEvent('download'), visitor.getByRole('link', { name: 'Download PDF' }).click()])
    expect(await pdfOf(pub)).toMatch(/^%PDF-1\.7/)
    await visitor.close()

    // By email: needs the local test mail server, which the container can't reach.
    if (!process.env.TORQ_E2E_URL) {
      sink = await smtpSink()
      const put = await page.request.put('/api/v1/settings/email', {
        data: { ...off, enabled: true, host: '127.0.0.1', port: sink.port, security: 'none', from_address: 'torq@example.test' }, headers,
      })
      expect(put.ok(), await put.text()).toBeTruthy()
      // An address an administrator sets counts as confirmed.
      const user = await page.request.post('/api/v1/users', {
        data: { username: 'v36-hanna', display_name: 'Hanna', password: 'correct-horse-battery', role: 'member', email: 'hanna@v36.test' }, headers,
      })
      expect(user.status(), await user.text()).toBe(201)
      userId = ((await user.json()) as { user: { id: number } }).user.id
      const hanna = await browser.newPage()
      const signIn = await hanna.request.post('/api/v1/auth/login', { data: { username: 'v36-hanna', password: 'correct-horse-battery' }, headers })
      expect(signIn.ok()).toBeTruthy()
      await hanna.goto(`/vehicles/${String(vehicleId)}/history/print`)
      await hanna.getByRole('button', { name: 'Send by email' }).click()
      await expect(hanna.getByText('The PDF is on its way to hanna@v36.test.')).toBeVisible()
      const box = sink
      await expect.poll(() => box.messages.filter((m) => m.includes('To: <hanna@v36.test>')).length, { timeout: 15_000 }).toBe(1)
      const mail = box.messages.find((m) => m.includes('To: <hanna@v36.test>')) ?? ''
      expect(mail).toContain('Content-Type: multipart/mixed')
      expect(mail).toMatch(/Content-Type: application\/pdf; name=torq-mercedes-benz-v36-golf-/)
      await hanna.close()
    }
  } finally {
    if (userId) await page.request.delete(`/api/v1/users/${String(userId)}`, { headers })
    await page.request.delete(`/api/v1/vehicles/${String(vehicleId)}`, { headers })
    if (sink) {
      await page.request.put('/api/v1/settings/email', { data: off, headers })
      sink.server.close()
    }
  }
})
