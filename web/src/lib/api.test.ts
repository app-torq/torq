import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from './api'

// FakeXHR answers every upload with the status and body set before the call.
class FakeXHR {
  static status = 200
  static responseText = ''
  status = 0
  responseText = ''
  withCredentials = false
  upload = { onprogress: null as unknown }
  onload: (() => void) | null = null
  onerror: (() => void) | null = null
  open() {}
  setRequestHeader() {}
  send() {
    this.status = FakeXHR.status
    this.responseText = FakeXHR.responseText
    queueMicrotask(() => this.onload?.())
  }
}

function respondUpload(status: number, responseText: string) {
  FakeXHR.status = status
  FakeXHR.responseText = responseText
  vi.stubGlobal('XMLHttpRequest', FakeXHR)
}

async function uploadError(): Promise<ApiError> {
  const file = new File(['x'], 'photo.jpg', { type: 'image/jpeg' })
  try {
    await api.upload('POST', '/vehicles/1/photos', file)
  } catch (err) {
    if (err instanceof ApiError) return err
    throw err
  }
  throw new Error('upload did not fail')
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('upload errors without a torq error body', () => {
  it('maps a proxy 413 to request.too_large', async () => {
    respondUpload(413, '<html><body>413 Request Entity Too Large</body></html>')
    const err = await uploadError()
    expect(err.status).toBe(413)
    expect(err.code).toBe('request.too_large')
  })

  it('maps a proxy 5xx to internal', async () => {
    respondUpload(502, '<html><body>502 Bad Gateway</body></html>')
    expect((await uploadError()).code).toBe('internal')
  })

  it('keeps request.failed for other statuses', async () => {
    respondUpload(403, 'Forbidden')
    expect((await uploadError()).code).toBe('request.failed')
  })

  it('prefers the torq error body over the status', async () => {
    respondUpload(413, JSON.stringify({ error: { code: 'attachment.too_large', params: { max_mb: 10 } } }))
    const err = await uploadError()
    expect(err.code).toBe('attachment.too_large')
    expect(err.params).toEqual({ max_mb: 10 })
  })
})

describe('request errors without a torq error body', () => {
  it('maps a proxy 413 to request.too_large', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response('<html>413</html>', { status: 413 }))))
    await expect(api.post('/vehicles', {})).rejects.toMatchObject({ status: 413, code: 'request.too_large' })
  })
})
