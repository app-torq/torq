import { createServer, type Server } from 'node:net'

export const headers = { 'X-Torq-Request': '1' }
/** Email settings that switch mail off again. */
export const off = { enabled: false, host: '', port: 587, security: 'starttls', username: '', password: '', from_address: '', from_name: '' }

/** A minimal SMTP server that keeps every message it receives. */
export async function smtpSink(): Promise<{ server: Server; port: number; messages: string[] }> {
  const messages: string[] = []
  const server = createServer((socket) => {
    let buf = ''
    let data = false
    socket.write('220 sink ESMTP\r\n')
    socket.on('data', (chunk) => {
      buf += chunk.toString('latin1')
      for (;;) {
        if (data) {
          const end = buf.indexOf('\r\n.\r\n')
          if (end < 0) return
          messages.push(buf.slice(0, end))
          buf = buf.slice(end + 5)
          data = false
          socket.write('250 OK\r\n')
          continue
        }
        const nl = buf.indexOf('\r\n')
        if (nl < 0) return
        const line = buf.slice(0, nl).toUpperCase()
        buf = buf.slice(nl + 2)
        if (line.startsWith('EHLO') || line.startsWith('HELO')) socket.write('250-sink\r\n250 8BITMIME\r\n')
        else if (line === 'DATA') {
          data = true
          socket.write('354 go ahead\r\n')
        } else if (line === 'QUIT') socket.end('221 bye\r\n')
        else socket.write('250 OK\r\n')
      }
    })
  })
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
  const address = server.address()
  return { server, port: typeof address === 'object' && address ? address.port : 0, messages }
}

/** Decodes the quoted-printable bodies enough to read a link. */
export function qpDecode(s: string): string {
  return s.replace(/=\r\n/g, '').replace(/=([0-9A-F]{2})/g, (_, h: string) => String.fromCharCode(parseInt(h, 16)))
}

export function linkIn(messages: string[], to: string, path: string): string {
  const msg = [...messages].reverse().find((m) => m.includes(`To: <${to}>`))
  const match = msg && new RegExp(`(https?://[^\\s"<>]+${path}#[A-Za-z0-9_-]+)`).exec(qpDecode(msg))
  if (!match?.[1]) throw new Error(`no ${path} link to ${to}`)
  return match[1]
}
