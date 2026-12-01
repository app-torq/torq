// A minimal OpenID Connect provider for the e2e suite (#46), with no
// dependencies beyond Node: discovery, keys, an authorize page where the test
// types a username (and groups) and approves or denies, the token endpoint
// with PKCE and client secret checks, and UserInfo. Never use it elsewhere.
import { createHash, generateKeyPairSync, randomBytes, sign } from 'node:crypto'
import { createServer } from 'node:http'

const port = Number(process.env.PORT ?? 18091)
const issuer = `http://127.0.0.1:${port}`
const clientId = process.env.CLIENT_ID ?? 'torq-e2e'
const clientSecret = process.env.CLIENT_SECRET ?? 'e2e-secret'

const { privateKey, publicKey } = generateKeyPairSync('rsa', { modulusLength: 2048 })
const jwk = { ...publicKey.export({ format: 'jwk' }), kid: 'e2e', alg: 'RS256', use: 'sig' }
const codes = new Map()
const tokens = new Map()

const b64url = (buf) => Buffer.from(buf).toString('base64url')
const random = () => randomBytes(16).toString('base64url')
const escape = (s) => String(s).replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)

function json(res, status, body) {
  res.writeHead(status, { 'Content-Type': 'application/json' })
  res.end(JSON.stringify(body))
}

function claimsFor(grant) {
  const name = grant.username
  return {
    sub: `e2e-${name}`, preferred_username: name, name: `E2E ${name}`, email: `${name}@id.test`, email_verified: true,
    groups: grant.groups ? grant.groups.split(',').map((g) => g.trim()).filter(Boolean) : [],
  }
}

function idToken(grant) {
  const now = Math.floor(Date.now() / 1000)
  const header = b64url(JSON.stringify({ alg: 'RS256', typ: 'JWT', kid: 'e2e' }))
  const payload = b64url(JSON.stringify({ iss: issuer, aud: clientId, iat: now, exp: now + 300, nonce: grant.nonce, ...claimsFor(grant) }))
  const signature = b64url(sign('sha256', Buffer.from(`${header}.${payload}`), privateKey))
  return `${header}.${payload}.${signature}`
}

function authorizePage(res, query) {
  const hidden = [...query].map(([k, v]) => `<input type="hidden" name="${escape(k)}" value="${escape(v)}">`).join('')
  res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
  res.end(`<!doctype html><title>Test ID</title><h1>Test ID</h1>
<form action="/authorize/decide" method="get">${hidden}
<label>Username <input name="username" required></label>
<label>Groups <input name="groups"></label>
<button name="decision" value="approve">Approve</button>
<button name="decision" value="deny" formnovalidate>Deny</button>
</form>`)
}

function decide(res, query) {
  const redirect = new URL(query.get('redirect_uri') ?? '')
  redirect.searchParams.set('state', query.get('state') ?? '')
  if (query.get('decision') === 'deny') {
    redirect.searchParams.set('error', 'access_denied')
  } else {
    const code = random()
    codes.set(code, {
      username: query.get('username'), groups: query.get('groups') ?? '', nonce: query.get('nonce'),
      challenge: query.get('code_challenge'), redirect: query.get('redirect_uri'),
    })
    redirect.searchParams.set('code', code)
  }
  res.writeHead(302, { Location: redirect.toString() })
  res.end()
}

async function token(req, res) {
  let body = ''
  for await (const chunk of req) body += chunk
  const form = new URLSearchParams(body)
  let id = form.get('client_id')
  let secret = form.get('client_secret')
  const basic = req.headers.authorization
  if (basic?.startsWith('Basic ')) {
    const [u, p] = Buffer.from(basic.slice(6), 'base64').toString().split(':')
    id = decodeURIComponent(u ?? '')
    secret = decodeURIComponent(p ?? '')
  }
  if (id !== clientId || secret !== clientSecret) return json(res, 401, { error: 'invalid_client' })
  const grant = codes.get(form.get('code'))
  codes.delete(form.get('code'))
  const verifier = createHash('sha256').update(form.get('code_verifier') ?? '').digest('base64url')
  if (!grant || grant.redirect !== form.get('redirect_uri') || verifier !== grant.challenge) {
    return json(res, 400, { error: 'invalid_grant' })
  }
  const access = random()
  tokens.set(access, grant)
  json(res, 200, { access_token: access, token_type: 'Bearer', expires_in: 300, id_token: idToken(grant) })
}

createServer((req, res) => {
  const url = new URL(req.url ?? '/', issuer)
  switch (`${req.method} ${url.pathname}`) {
    case 'GET /health':
      return json(res, 200, { ok: true })
    case 'GET /.well-known/openid-configuration':
      return json(res, 200, {
        issuer, authorization_endpoint: `${issuer}/authorize`, token_endpoint: `${issuer}/token`,
        userinfo_endpoint: `${issuer}/userinfo`, jwks_uri: `${issuer}/jwks`, response_types_supported: ['code'],
        subject_types_supported: ['public'], id_token_signing_alg_values_supported: ['RS256'], code_challenge_methods_supported: ['S256'],
      })
    case 'GET /jwks':
      return json(res, 200, { keys: [jwk] })
    case 'GET /authorize':
      if (url.searchParams.get('client_id') !== clientId || url.searchParams.get('code_challenge_method') !== 'S256') {
        return json(res, 400, { error: 'invalid_request' })
      }
      return authorizePage(res, url.searchParams)
    case 'GET /authorize/decide':
      return decide(res, url.searchParams)
    case 'POST /token':
      return void token(req, res)
    case 'GET /userinfo': {
      const grant = tokens.get((req.headers.authorization ?? '').replace(/^Bearer /, ''))
      return grant ? json(res, 200, claimsFor(grant)) : json(res, 401, { error: 'invalid_token' })
    }
    default:
      return json(res, 404, { error: 'not_found' })
  }
}).listen(port, '127.0.0.1')
