// An application next to the agent. One process, one SQLite, three doors:
//   127.0.0.1:8001/mcp   its tools, for the agent
//   127.0.0.1:8001/hook  what the program of the agent asks before it uses a tool
//   127.0.0.1:3000       its panel, for the person in charge; Ahoy gives it an address
import http from 'node:http'
import { createHash } from 'node:crypto'
import { DatabaseSync } from 'node:sqlite'

const db = new DatabaseSync(process.env.APP_DB || '/data/app/expenses.db')
db.exec(`
  PRAGMA journal_mode = WAL;
  CREATE TABLE IF NOT EXISTS expenses (
    id INTEGER PRIMARY KEY, what TEXT NOT NULL, cents INTEGER NOT NULL, at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
  CREATE TABLE IF NOT EXISTS requests (
    id INTEGER PRIMARY KEY, print TEXT NOT NULL, tool TEXT NOT NULL, input TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'waiting', at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
`)

// --- The tools of the agent ---

const text = { type: 'string' }
const TOOLS = {
  add_expense: {
    description: 'Write down an expense.',
    inputSchema: { type: 'object', properties: { what: text, amount: { type: 'number', exclusiveMinimum: 0 } }, required: ['what', 'amount'], additionalProperties: false },
    run({ what, amount }) {
      if (typeof what !== 'string' || !what.trim() || !(amount > 0)) throw new Error('what and an amount over 0 are needed')
      const { lastInsertRowid } = db.prepare('INSERT INTO expenses (what, cents) VALUES (?, ?)').run(what.trim(), Math.round(amount * 100))
      return { id: Number(lastInsertRowid) }
    },
  },
  list_expenses: {
    description: 'The last 100 expenses, and the total of all of them.',
    inputSchema: { type: 'object', properties: {}, additionalProperties: false },
    run: () => ({ total: total(), expenses: expenses().map((e) => ({ id: e.id, what: e.what, amount: e.cents / 100, at: e.at })) }),
  },
  delete_expense: {
    description: 'Delete an expense for good.',
    inputSchema: { type: 'object', properties: { id: { type: 'integer' } }, required: ['id'], additionalProperties: false },
    run({ id }) {
      if (!Number.isInteger(id) || !db.prepare('DELETE FROM expenses WHERE id = ?').run(id).changes) throw new Error('there is no such expense')
      return { deleted: id }
    },
  },
}
const expenses = () => db.prepare('SELECT * FROM expenses ORDER BY id DESC LIMIT 100').all()
const total = () => db.prepare('SELECT COALESCE(SUM(cents), 0) AS n FROM expenses').get().n / 100

function mcp({ method, params }) {
  if (method === 'initialize') {
    return { protocolVersion: params.protocolVersion, capabilities: { tools: {} }, serverInfo: { name: 'expenses', version: '1' } }
  }
  if (method === 'ping') return {}
  if (method === 'tools/list') return { tools: Object.entries(TOOLS).map(([name, { run, ...tool }]) => ({ name, ...tool })) }
  if (method === 'tools/call' && Object.hasOwn(TOOLS, params?.name)) {
    try {
      return { content: [{ type: 'text', text: JSON.stringify(TOOLS[params.name].run(params.arguments ?? {})) }] }
    } catch (e) {
      return { isError: true, content: [{ type: 'text', text: e.message }] }
    }
  }
}

// --- The hook ---

// It does not wait for the person: it refuses at once, and lets the same call
// through, once, after they approve it. Which tools come here is said where the
// hook is set up, not here. Returns why not, or nothing.
function refusal(tool, input) {
  const asked = JSON.stringify(input)
  const print = createHash('sha256').update(tool + '\n' + asked).digest('hex')
  if (db.prepare("UPDATE requests SET state = 'used' WHERE id = (SELECT id FROM requests WHERE print = ? AND state = 'approved' LIMIT 1)").run(print).changes) return
  let request = db.prepare("SELECT id FROM requests WHERE print = ? AND state = 'waiting'").get(print)
  request ??= db.prepare('INSERT INTO requests (print, tool, input) VALUES (?, ?, ?) RETURNING id').get(print, tool, asked)
  return `This needs the approval of the person in charge. It is request ${request.id} in the panel of the bot. Say so with reply and end your turn. When they say that it is approved, make exactly the same call again.`
}

function hook(ask) {
  // Claude Code and Codex say tool_name and tool_input; rness, tool and args.
  const rness = ask.tool !== undefined
  const reason = refusal(ask.tool_name ?? ask.tool, ask.tool_input ?? ask.args)
  if (!reason) return rness ? { kind: 'allow' } : {}
  return rness ? { kind: 'deny', reason } : { hookSpecificOutput: { hookEventName: 'PreToolUse', permissionDecision: 'deny', permissionDecisionReason: reason } }
}

function read(req, done) {
  let body = ''
  req.on('data', (d) => { body += d; if (body.length > 1e6) req.destroy() })
  req.on('end', () => done(body))
}

http.createServer((req, res) => {
  if (req.method !== 'POST' || req.headers.origin) return res.writeHead(405).end()
  const answer = (v) => res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify(v))
  read(req, (body) => {
    try {
      const m = JSON.parse(body)
      if (req.url === '/hook') return answer(hook(m))
      if (m.id === undefined) return res.writeHead(202).end()
      const result = mcp(m)
      answer({ jsonrpc: '2.0', id: m.id, ...(result ? { result } : { error: { code: -32601, message: 'it does not exist' } }) })
    } catch (e) {
      console.error(e)
      res.writeHead(400).end()
    }
  })
}).listen(8001, '127.0.0.1')

// --- The panel of the person ---

const safe = (s) => String(s).replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
const row = (...cells) => `<tr>${cells.map((c) => `<td>${c}</td>`).join('')}</tr>`

function panel() {
  const waiting = db.prepare("SELECT * FROM requests WHERE state = 'waiting' ORDER BY id").all()
  return `<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>Expenses</title>
<style>body{font:16px system-ui;max-width:720px;margin:32px auto;padding:0 16px}table{width:100%;border-collapse:collapse}td{padding:8px 4px;border-top:1px solid #ddd}td:last-child{text-align:right}button{font:inherit}form{display:inline}</style>
<h1>Expenses</h1>
<h2>Waiting for you</h2>
${waiting.length ? `<table>${waiting.map((r) => row(r.id, `${safe(r.tool)}<br><code>${safe(r.input)}</code>`,
    `<form method="post" action="/requests/${r.id}"><button name="state" value="approved">Approve</button> <button name="state" value="refused">Refuse</button></form>`)).join('')}</table>` : '<p>Nothing.</p>'}
<h2>Total: ${total().toFixed(2)}</h2>
<table>${expenses().map((e) => row(e.id, safe(e.what), (e.cents / 100).toFixed(2))).join('')}</table></html>`
}

http.createServer((req, res) => {
  const id = req.url.match(/^\/requests\/(\d+)$/)?.[1]
  if (req.method === 'POST' && id) {
    return read(req, (body) => {
      const state = new URLSearchParams(body).get('state')
      if (!['approved', 'refused'].includes(state)) return res.writeHead(400).end()
      db.prepare("UPDATE requests SET state = ? WHERE id = ? AND state = 'waiting'").run(state, Number(id))
      res.writeHead(303, { location: '/' }).end()
    })
  }
  if (req.method !== 'GET' || req.url !== '/') return res.writeHead(404).end()
  // Nothing about who may show it inside of another page: Ahoy says that only it may.
  res.writeHead(200, { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store', 'content-security-policy': "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'" }).end(panel())
}).listen(3000, '127.0.0.1')
