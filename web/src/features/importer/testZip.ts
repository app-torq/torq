// Builds small ZIP files for tests the way Go's archive/zip writes them: flag
// bit 3 (data descriptor) set and sizes 0 in the local headers, the real
// sizes only in the data descriptor and the central directory.

export interface FixtureEntry {
  name: string
  data: string
  deflate?: boolean
}

async function deflateRaw(data: BufferSource): Promise<Uint8Array<ArrayBuffer>> {
  // jsdom's Blob has no stream(), so feed the bytes through a ReadableStream.
  const input = new ReadableStream<BufferSource>({
    start(controller) {
      controller.enqueue(data)
      controller.close()
    },
  })
  const stream = input.pipeThrough(new CompressionStream('deflate-raw'))
  return new Uint8Array(await new Response(stream).arrayBuffer())
}

export async function buildZip(entries: FixtureEntry[]): Promise<Uint8Array<ArrayBuffer>> {
  const enc = new TextEncoder()
  const parts: Uint8Array<ArrayBuffer>[] = []
  const central: Uint8Array<ArrayBuffer>[] = []
  let offset = 0
  for (const entry of entries) {
    const name = enc.encode(entry.name)
    const plain = enc.encode(entry.data)
    const method = entry.deflate ? 8 : 0
    const body = entry.deflate ? await deflateRaw(plain) : plain

    const local = new Uint8Array(30 + name.length)
    const lv = new DataView(local.buffer)
    lv.setUint32(0, 0x04034b50, true)
    lv.setUint16(4, 20, true)
    lv.setUint16(6, 0x0808, true)
    lv.setUint16(8, method, true)
    lv.setUint16(26, name.length, true)
    local.set(name, 30)

    const desc = new Uint8Array(16)
    const dv = new DataView(desc.buffer)
    dv.setUint32(0, 0x08074b50, true)
    dv.setUint32(8, body.length, true)
    dv.setUint32(12, plain.length, true)

    const cen = new Uint8Array(46 + name.length)
    const cv = new DataView(cen.buffer)
    cv.setUint32(0, 0x02014b50, true)
    cv.setUint16(4, 20, true)
    cv.setUint16(6, 20, true)
    cv.setUint16(8, 0x0808, true)
    cv.setUint16(10, method, true)
    cv.setUint32(20, body.length, true)
    cv.setUint32(24, plain.length, true)
    cv.setUint16(28, name.length, true)
    cv.setUint32(42, offset, true)
    cen.set(name, 46)

    parts.push(local, body, desc)
    central.push(cen)
    offset += local.length + body.length + desc.length
  }
  const cdSize = central.reduce((n, c) => n + c.length, 0)
  const eocd = new Uint8Array(22)
  const ev = new DataView(eocd.buffer)
  ev.setUint32(0, 0x06054b50, true)
  ev.setUint16(8, entries.length, true)
  ev.setUint16(10, entries.length, true)
  ev.setUint32(12, cdSize, true)
  ev.setUint32(16, offset, true)

  const all = [...parts, ...central, eocd]
  const out = new Uint8Array(all.reduce((n, c) => n + c.length, 0))
  let pos = 0
  for (const c of all) {
    out.set(c, pos)
    pos += c.length
  }
  return out
}
