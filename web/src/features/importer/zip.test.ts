import { describe, expect, it } from 'vitest'
import { buildZip } from './testZip'
import { isZip, readTorqJsonFromZip, ZipReadError } from './zip'

const history = JSON.stringify({ schema: 'torq.vehicle-history/v1', vehicle: { make: 'VW', model: 'Golf' } })

async function zipBlob(entries: Parameters<typeof buildZip>[0]): Promise<Blob> {
  return new Blob([await buildZip(entries)], { type: 'application/zip' })
}

async function reason(p: Promise<unknown>): Promise<string> {
  try {
    await p
  } catch (err) {
    return err instanceof ZipReadError ? err.reason : 'other'
  }
  return 'none'
}

describe('readTorqJsonFromZip', () => {
  it('reads a stored root-level JSON', async () => {
    const blob = await zipBlob([
      { name: 'docs/manual.pdf', data: '%PDF-1.4 manual' },
      { name: 'golf-history.json', data: history },
      { name: 'golf-handover.pdf', data: '%PDF-1.4 summary' },
    ])
    await expect(readTorqJsonFromZip(blob)).resolves.toBe(history)
  })

  it('reads a deflated root-level JSON', async () => {
    const blob = await zipBlob([{ name: 'GOLF.JSON', data: history, deflate: true }])
    await expect(readTorqJsonFromZip(blob)).resolves.toBe(history)
  })

  it('ignores JSON files in folders', async () => {
    const blob = await zipBlob([
      { name: 'docs/x.json', data: '{"nested":true}' },
      { name: 'history.json', data: history },
    ])
    await expect(readTorqJsonFromZip(blob)).resolves.toBe(history)
  })

  it('rejects a ZIP without a root-level JSON', async () => {
    const blob = await zipBlob([
      { name: 'docs/x.json', data: '{}' },
      { name: 'missing-files.txt', data: 'a.pdf' },
    ])
    expect(await reason(readTorqJsonFromZip(blob))).toBe('no_history')
  })

  it('rejects a file that is not a ZIP', async () => {
    const blob = new Blob([history], { type: 'application/json' })
    expect(await reason(readTorqJsonFromZip(blob))).toBe('not_zip')
    expect(await isZip(blob)).toBe(false)
  })

  it('rejects a history file above the limit', async () => {
    const blob = await zipBlob([{ name: 'history.json', data: history, deflate: true }])
    expect(await reason(readTorqJsonFromZip(blob, 10))).toBe('too_large')
  })

  it('detects ZIPs by their magic bytes', async () => {
    expect(await isZip(await zipBlob([{ name: 'a.json', data: '{}' }]))).toBe(true)
  })
})
