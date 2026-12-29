// Links of one use to the screen of Chrome. One process with two sides:
//   127.0.0.1:8001  the tool `create_link`, over MCP, only for the agent
//   127.0.0.1:8000  the page a person opens; Ahoy gives it a public address
import http from 'node:http'
import net from 'node:net'
import { createHash, randomBytes } from 'node:crypto'

const PUBLIC = (process.env.LINKS_URL || '').replace(/\/$/, '') // the public address of this page
const SCREEN = { host: '127.0.0.1', port: 6080 } // noVNC
const OPEN_FOR = 15 * 60_000 // to open the link
const USE_FOR = 60 * 60_000 // to use the screen

const links = new Map() // print of the link -> { until, used }
const visits = new Map() // print of the cookie -> { until, sockets }
const secret = () => randomBytes(32).toString('base64url')
const print = (s) => createHash('sha256').update(s).digest('hex')

// --- The tool of the agent ---

const TOOL = {
  name: 'create_link',
  description: 'Makes a link of one use, for a person to see and use your Chrome, for example to sign in or to solve a captcha. Whoever opens it can use the accounts that are open in Chrome: send it only in the conversation where you were asked for the work.',
  inputSchema: { type: 'object', properties: {}, additionalProperties: false },
}

function call({ method, params }) {
  if (method === 'initialize') {
    return { protocolVersion: params.protocolVersion, capabilities: { tools: {} }, serverInfo: { name: 'links', version: '1' } }
  }
  if (method === 'ping') return {}
  if (method === 'tools/list') return { tools: [TOOL] }
  if (method === 'tools/call' && params?.name === TOOL.name) {
    if (!PUBLIC) return { isError: true, content: [{ type: 'text', text: 'This page is off: the person in charge has to turn it on in Ahoy.' }] }
    const s = secret()
    links.set(print(s), { until: Date.now() + OPEN_FOR, used: false })
    return { content: [{ type: 'text', text: `${PUBLIC}/e/${s}\nIt serves once and ends in 15 minutes. Ask the person to write "done" here when they finish.` }] }
  }
}

http.createServer((req, res) => {
  // A page open in Chrome cannot call here: the browser sends Origin.
  if (req.headers.origin || !/^application\/json/.test(req.headers['content-type'] || '')) return res.writeHead(403).end()
  let body = ''
  req.on('data', (d) => { body += d; if (body.length > 1e6) req.destroy() })
  req.on('end', () => {
    let m
    try { m = JSON.parse(body) } catch { return res.writeHead(400).end() }
    if (m.id === undefined) return res.writeHead(202).end()
    const result = call(m)
    const answer = result ? { result } : { error: { code: -32601, message: 'it does not exist' } }
    res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify({ jsonrpc: '2.0', id: m.id, ...answer }))
  })
}).listen(8001, '127.0.0.1')

// --- The page of the person ---

const page = (res, status, body, headers = {}) => res.writeHead(status, {
  'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store', 'referrer-policy': 'no-referrer', ...headers,
}).end(`<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>Browser</title>
<style>body{font:16px system-ui;margin:0;height:100vh;display:flex;flex-direction:column}main{margin:auto;text-align:center;padding:24px}
button{font:inherit;padding:10px 18px}header{display:flex;justify-content:space-between;align-items:center;padding:8px 12px}iframe{flex:1;border:0}</style>${body}</html>`)

function visitOf(req) {
  const cookie = /(?:^|; )visit=([\w-]+)/.exec(req.headers.cookie || '')
  const v = cookie && visits.get(print(cookie[1]))
  return v && v.until > Date.now() ? v : undefined
}

function end(v) {
  v.until = 0
  for (const s of v.sockets) s.destroy()
}

const web = http.createServer((req, res) => {
  const path = new URL(req.url, 'http://x').pathname
  const link = path.startsWith('/e/') && links.get(print(path.slice(3)))
  if (path.startsWith('/e/')) {
    if (!link || link.used || link.until < Date.now()) return page(res, 410, '<main><h1>This link no longer works</h1><p>It was used, or it ended. Ask for another.</p></main>')
    // Opening the page does not spend it, or the preview of a chat would.
    if (req.method !== 'POST') return page(res, 200, '<main><h1>You are asked for help in a browser</h1><p>This link serves once.</p><form method="post"><button>Open</button></form></main>')
    link.used = true
    const s = secret()
    const v = { until: Date.now() + USE_FOR, sockets: new Set() }
    visits.set(print(s), v)
    setTimeout(() => end(v), USE_FOR).unref()
    const secure = PUBLIC.startsWith('https:') ? '; Secure' : ''
    return res.writeHead(303, { location: '/', 'set-cookie': `visit=${s}; HttpOnly; SameSite=Lax; Path=/; Max-Age=${USE_FOR / 1000}${secure}` }).end()
  }
  const v = visitOf(req)
  if (!v) return page(res, 403, '<main><h1>You cannot get in</h1><p>A new link is needed.</p></main>')
  if (path === '/done' && req.method === 'POST') {
    end(v)
    return page(res, 200, '<main><h1>Thank you</h1><p>You can close this page. Write "done" in the conversation.</p></main>')
  }
  if (path === '/') return page(res, 200, '<header>The browser of the bot<form method="post" action="/done"><button>Done</button></form></header><iframe src="/vnc.html?autoconnect=1&resize=scale"></iframe>')
  if (req.method !== 'GET') return res.writeHead(405).end()
  http.get({ ...SCREEN, path: req.url }, (r) => { res.writeHead(r.statusCode, r.headers); r.pipe(res) }).on('error', () => res.writeHead(502).end())
})

// The picture, the mouse and the keyboard go over a WebSocket.
web.on('upgrade', (req, socket, head) => {
  socket.on('error', () => {})
  const v = visitOf(req)
  const sameSite = req.headers.origin === PUBLIC
  if (!v || !sameSite) return socket.end('HTTP/1.1 403 Forbidden\r\n\r\n')
  const to = net.connect(SCREEN)
  to.on('error', () => socket.destroy()).on('close', () => socket.destroy())
  v.sockets.add(socket)
  socket.on('close', () => { v.sockets.delete(socket); to.destroy() })
  const headers = Object.entries(req.headers).filter(([k]) => k !== 'cookie').map(([k, x]) => `${k}: ${x}\r\n`).join('')
  to.write(`GET ${req.url} HTTP/1.1\r\n${headers}\r\n`)
  to.write(head)
  socket.pipe(to).pipe(socket)
})
web.listen(8000, '127.0.0.1')

setInterval(() => {
  for (const all of [links, visits]) for (const [k, x] of all) if (x.until < Date.now() - USE_FOR) all.delete(k)
}, 60_000)
