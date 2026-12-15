import type { Client } from '../api'
import type { Action, Draft, KV, Resource } from '../model'

type CredentialInput = Parameters<Client['createCredential']>[0]
type Auth = Omit<CredentialInput, 'name'> & { header?: string }

// Read literal shell words only. Never evaluate commands, variables or files.
function words(text: string) {
  const result: string[] = []
  let word = '', quote = '', started = false
  const input = text.trim().replaceAll('\r\n', '\n')
  for (let i = 0; i < input.length; i++) {
    const c = input[i]
    if (c === '\\' && quote !== "'") {
      const next = input[++i]
      if (!next) throw Error('Incomplete escape at the end of the command.')
      if (next === '\n') continue
      word += quote && !'\\$"`'.includes(next) ? '\\' + next : next
    } else if (quote && c === quote) {
      quote = ''
    } else if (!quote && (c === '"' || c === "'")) {
      quote = c
    } else if (!quote && /\s/.test(c)) {
      if (started) result.push(word)
      started = false
      word = ''
      continue
    } else {
      if ((!quote && /[;&|<>]/.test(c)) ||
          (quote !== "'" && (c === '`' || (c === '$' && /[\w{(]/.test(input[i+1] ?? '')))))
        throw Error('Use a single literal curl request. Quote URLs containing & and remove shell expressions.')
      word += c
    }
    started = true
  }
  if (quote) throw Error('Close the unmatched quote in the curl command.')
  if (started) result.push(word)
  if (result.shift() !== 'curl') throw Error('Paste a command starting with curl.')
  return result
}

function basic(value: string): Auth {
  const colon = value.indexOf(':')
  if (colon < 1 || colon === value.length - 1) throw Error('Basic authentication needs a username and password.')
  return { kind: 'basic', username: value.slice(0, colon), secret: value.slice(colon + 1) }
}

function authorization(value: string): Auth {
  if (/^bearer\b/i.test(value)) {
    const token = /^bearer\s+(\S+)$/i.exec(value)?.[1]
    if (!token) throw Error('Invalid Bearer authorization.')
    return { kind: 'bearer', secret: token }
  }
  if (/^basic\b/i.test(value)) {
    try {
      const bytes = Uint8Array.from(atob(value.slice(5).trim()), c => c.charCodeAt(0))
      return basic(new TextDecoder('utf-8', { fatal: true }).decode(bytes))
    } catch {
      throw Error('Invalid Basic authorization.')
    }
  }
  return { kind: 'api_key', header: 'Authorization', secret: value }
}

export function parseCurl(text: string) {
  const args = words(text)
  const headers: KV[] = []
  let url = '', method = '', auth: Auth | undefined, body: unknown
  for (let i = 0; i < args.length; i++) {
    const arg = args[i]
    if (arg === '--location' || arg === '-L') continue
    const inline = /^(--[\w-]+)=(.*)$/s.exec(arg) ?? /^(-[XHdu])(.+)$/s.exec(arg)
    const flag = inline?.[1] ?? arg
    const take = () => {
      const value = inline?.[2] ?? args[++i]
      if (!value) throw Error('Missing curl option value.')
      return value
    }
    if (flag === '--url' || !arg.startsWith('-')) {
      if (url) throw Error('Import one URL at a time.')
      url = flag === '--url' ? take() : arg
    } else if (flag === '-X' || flag === '--request') {
      method = take().toUpperCase()
      if (!['GET', 'POST', 'PUT', 'PATCH', 'DELETE'].includes(method))
        throw Error('Choose a method supported by the request editor.')
    } else if (flag === '-u' || flag === '--user') {
      if (auth) throw Error('Only one authentication method can be imported.')
      auth = basic(take())
    } else if (flag === '-H' || flag === '--header') {
      const line = take()
      const split = line.indexOf(':')
      const key = line.slice(0, split).trim()
      const value = line.slice(split + 1).trim()
      if (split < 1 || !/^[\w!#$%&'*+.^`|~-]+$/.test(key) || /[\r\n]/.test(line))
        throw Error('Use headers in the form Name: value.')
      if (/^(cookie|proxy-authorization)$/i.test(key)) throw Error('Remove cookies and proxy credentials before importing.')
      if (/^(authorization|x-api-key)$/i.test(key)) {
        if (auth || !value) throw Error('Supply one non-empty authentication header.')
        auth = /^authorization$/i.test(key) ? authorization(value) : { kind: 'api_key', secret: value }
      } else {
        headers.push({ key, value })
      }
    } else if (['-d', '--data', '--data-raw', '--data-binary'].includes(flag)) {
      if (body !== undefined) throw Error('Use one JSON body.')
      try {
        body = JSON.parse(take())
      } catch {
        throw Error('Paste an inline JSON body. Files and form data are not supported.')
      }
    } else {
      throw Error('Unsupported curl option. Use URL, method, headers, Basic auth and inline JSON only.')
    }
  }
  if (!/^https?:\/\//i.test(url) || !URL.canParse(url) || /\s/.test(url))
    throw Error('Enter a valid HTTP or HTTPS URL.')
  const endpoint = new URL(url)
  if (endpoint.username || endpoint.password || endpoint.hash)
    throw Error('Remove credentials and fragments from the URL.')
  return { endpoint, headers, body, auth, method: method || (body === undefined ? 'GET' : 'POST') }
}

// Validate the entire command before creating any credential. Only the reference
// crosses into the editable source draft.
export async function importCurl(text: string, target: 'poll' | 'action',
  client: Pick<Client, 'createCredential'>, credentials: Resource[]) {
  const { endpoint, headers, body, auth, method } = parseCurl(text)
  if (target === 'action' && body !== undefined &&
      (!body || typeof body !== 'object' || Array.isArray(body)))
    throw Error('HTTP actions require a JSON object body.')
  const query: KV[] = []
  endpoint.searchParams.forEach((value, key) => query.push({ key, value }))
  if (query.some(p => !p.key)) throw Error('Query parameters must have names.')
  let credential: Resource | undefined
  if (auth) {
    const base = `${endpoint.hostname} ${auth.kind}`
    let name = base
    const names = new Set(credentials.map(c => c.name))
    for (let n = 2; names.has(name); n++) name = `${base} ${n}`
    try {
      credential = await client.createCredential({
        name, kind: auth.kind, secret: auth.secret, ...(auth.username && { username: auth.username }),
      })
    } catch {
      throw Error('Could not save the credential. Check project access and try again.')
    }
  }
  if (target === 'action') {
    // Actions store query parameters in the destination URL, not a query array.
    if (auth?.header && credential)
      headers.push({ key: auth.header, value: '', credential_ref: credential.id })
    const patch: Partial<Action> = {
      url: endpoint.href, method, headers, body: body as Action['body'],
      credential_ref: auth?.header ? undefined : credential?.id,
    }
    return { target, patch, credential } as const
  }
  endpoint.search = ''
  const patch: Partial<Draft> = {
    url: endpoint.href, method, headers, query, body,
    auth: credential && auth ? {
      kind: auth.kind, credential_ref: credential.id, ...(auth.header && { header_name: auth.header }),
    } : undefined,
  }
  return { target, patch, credential } as const
}
