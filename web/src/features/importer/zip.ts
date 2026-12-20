// Reads the torq history JSON out of a handover package (ZIP) without loading
// the whole archive: packages with manuals can be hundreds of MB. Only the end
// of the file (central directory) and the one entry are read via Blob.slice.
// Sizes, method and offsets come from the central directory, because Go's
// archive/zip writes data descriptors and leaves them 0 in the local header.

/** Why a ZIP could not be read: not a ZIP, no root-level JSON, unsupported (ZIP64, encrypted, method) or too large. */
export type ZipReadReason = 'not_zip' | 'no_history' | 'unsupported' | 'too_large'

/** Error thrown by readTorqJsonFromZip. */
export class ZipReadError extends Error {
  readonly reason: ZipReadReason
  constructor(reason: ZipReadReason) {
    super(`zip: ${reason}`)
    this.name = 'ZipReadError'
    this.reason = reason
  }
}

const EOCD_SIG = 0x06054b50
const CEN_SIG = 0x02014b50
const LOC_SIG = 0x04034b50
const EOCD_LEN = 22
const MAX_COMMENT = 0xffff

async function readBytes(file: Blob, start: number, end: number): Promise<Uint8Array<ArrayBuffer>> {
  const part = file.slice(start, end)
  if (typeof part.arrayBuffer === 'function') return new Uint8Array(await part.arrayBuffer())
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      resolve(new Uint8Array(reader.result instanceof ArrayBuffer ? reader.result : new ArrayBuffer(0)))
    }
    reader.onerror = () => {
      reject(reader.error ?? new Error('read failed'))
    }
    reader.readAsArrayBuffer(part)
  })
}

const view = (b: Uint8Array) => new DataView(b.buffer, b.byteOffset, b.byteLength)

/** Detects a ZIP by its magic bytes "PK\x03\x04", independent of file name and MIME type. */
export async function isZip(file: Blob): Promise<boolean> {
  if (file.size < 4) return false
  const head = await readBytes(file, 0, 4)
  return view(head).getUint32(0, true) === LOC_SIG
}

async function inflateRaw(data: BufferSource, maxBytes: number): Promise<Uint8Array<ArrayBuffer>> {
  const input = new ReadableStream<BufferSource>({
    start(controller) {
      controller.enqueue(data)
      controller.close()
    },
  })
  const reader = input.pipeThrough(new DecompressionStream('deflate-raw')).getReader()
  const chunks: Uint8Array[] = []
  let total = 0
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    total += value.byteLength
    if (total > maxBytes) {
      await reader.cancel()
      throw new ZipReadError('too_large')
    }
    chunks.push(value)
  }
  const out = new Uint8Array(total)
  let pos = 0
  for (const c of chunks) {
    out.set(c, pos)
    pos += c.byteLength
  }
  return out
}

/**
 * Returns the text of the first root-level `.json` entry of a ZIP (the torq
 * history export in a handover package). Throws ZipReadError; an extracted
 * JSON above maxBytes fails with reason `too_large`.
 */
export async function readTorqJsonFromZip(file: Blob, maxBytes = Number.POSITIVE_INFINITY): Promise<string> {
  const tailStart = Math.max(0, file.size - EOCD_LEN - MAX_COMMENT)
  const tail = await readBytes(file, tailStart, file.size)
  const tv = view(tail)
  let eocd = -1
  for (let i = tail.byteLength - EOCD_LEN; i >= 0; i--) {
    if (tv.getUint32(i, true) === EOCD_SIG) {
      eocd = i
      break
    }
  }
  if (eocd < 0) throw new ZipReadError('not_zip')
  const entries = tv.getUint16(eocd + 10, true)
  const cdSize = tv.getUint32(eocd + 12, true)
  const cdOffset = tv.getUint32(eocd + 16, true)
  if (entries === 0xffff || cdSize === 0xffffffff || cdOffset === 0xffffffff) throw new ZipReadError('unsupported')
  if (cdOffset + cdSize > file.size) throw new ZipReadError('not_zip')

  const cd = await readBytes(file, cdOffset, cdOffset + cdSize)
  const cv = view(cd)
  const names = new TextDecoder()
  for (let p = 0, n = 0; n < entries; n++) {
    if (p + 46 > cd.byteLength || cv.getUint32(p, true) !== CEN_SIG) throw new ZipReadError('not_zip')
    const flags = cv.getUint16(p + 8, true)
    const method = cv.getUint16(p + 10, true)
    const compressed = cv.getUint32(p + 20, true)
    const size = cv.getUint32(p + 24, true)
    const nameLen = cv.getUint16(p + 28, true)
    const extraLen = cv.getUint16(p + 30, true)
    const commentLen = cv.getUint16(p + 32, true)
    const localOffset = cv.getUint32(p + 42, true)
    const name = names.decode(cd.subarray(p + 46, p + 46 + nameLen))
    p += 46 + nameLen + extraLen + commentLen
    if (name.includes('/') || !name.toLowerCase().endsWith('.json')) continue

    if (compressed === 0xffffffff || size === 0xffffffff || localOffset === 0xffffffff) throw new ZipReadError('unsupported')
    if (flags & 1 || (method !== 0 && method !== 8)) throw new ZipReadError('unsupported')
    if (size > maxBytes) throw new ZipReadError('too_large')
    const local = view(await readBytes(file, localOffset, localOffset + 30))
    if (local.byteLength < 30 || local.getUint32(0, true) !== LOC_SIG) throw new ZipReadError('not_zip')
    const dataStart = localOffset + 30 + local.getUint16(26, true) + local.getUint16(28, true)
    if (dataStart + compressed > file.size) throw new ZipReadError('not_zip')
    const raw = await readBytes(file, dataStart, dataStart + compressed)
    const bytes = method === 0 ? raw : await inflateRaw(raw, maxBytes)
    if (bytes.byteLength > maxBytes) throw new ZipReadError('too_large')
    return new TextDecoder().decode(bytes)
  }
  throw new ZipReadError('no_history')
}
