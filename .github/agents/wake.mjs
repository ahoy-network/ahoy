// Checks that a message wakes the real Claude Code and Codex, connected with the
// real `ahoy`, and that what their owner writes goes in the chat as it is. The model and the server of Ahoy are pretend ones, so it needs no
// account. It runs on every system:
//
//   npm install --prefix DIR node-pty @anthropic-ai/claude-code @openai/codex
//   node .github/agents/wake.mjs DIR AHOY [claude|codex]
import { execFileSync, spawn, spawnSync } from 'node:child_process'
import { createHash, randomUUID } from 'node:crypto'
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import http from 'node:http'
import { createRequire } from 'node:module'
import { userInfo } from 'node:os'
import { delimiter, dirname, join, resolve } from 'node:path'

const [tools, built, only] = [resolve(process.argv[2]), resolve(process.argv[3]), process.argv[4]]
const pty = createRequire(join(tools, 'package.json'))('node-pty')
const windows = process.platform === 'win32'
// It is short because Codex puts a socket in it. On Windows it is in the profile
// of the user, which others cannot read, and not where the environment says: that
// may be of whoever started this as another user. Many have a space or an accent
// in their name, and so in every path.
const home = realpathSync(mkdtempSync(join(windows ? userInfo().homedir : '/tmp', windows ? 'José A-' : 'aw-')))
if (windows) {
  process.env.TEMP = process.env.TMP = join(home, 'tmp')
  mkdirSync(process.env.TEMP)
}
const work = join(home, 'work')
const ahoy = windows ? join(home, 'bin', 'ahoy.exe') : built
const secret = 'ahm_pretend'
const KEY = 'pretend-key-0000000'

const started = Date.now()
const lines = []
const log = (...a) => {
  const line = `${((Date.now() - started) / 1000).toFixed(1)}s ${a.join(' ')}`
  lines.push(line)
  console.log(line)
}
const pause = (ms) => new Promise((r) => setTimeout(r, ms))
const body = (req) =>
  new Promise((r) => {
    let b = ''
    req.on('data', (d) => (b += d))
    req.on('end', () => r(b))
  })
const listen = (handle) =>
  new Promise((r) => {
    const s = http.createServer((req, res) =>
      handle(req, res).catch((e) => {
        log('a pretend server failed:', e.stack)
        res.destroy()
      }),
    )
    s.listen(0, '127.0.0.1', () => r(`http://127.0.0.1:${s.address().port}`))
  })

// What the pretend Ahoy saw.
let calls = []
let states = []
let waiting = null // the item there is to wake for
let confirmed = 0
let direct = null // what the owner wrote, when that is what there is
let answers = []
let told = '' // what the model was last told

// What installs it on Windows: the script and a release.
const pack = `ahoy_windows_${process.arch === 'arm64' ? 'arm64' : 'amd64'}.tar.gz`
const published = {
  '/install.ps1': () =>
    readFileSync(join(import.meta.dirname, 'install.ps1'), 'utf8').replace('@SERVER@', () => `'${server}'`),
  [`/latest/download/${pack}`]: () => readFileSync(join(home, pack)),
  '/latest/download/checksums.txt': () =>
    `${createHash('sha256').update(readFileSync(join(home, pack))).digest('hex')}  ${pack}\n`,
}

const server = await listen(async (req, res) => {
  const raw = await body(req)
  const { pathname, searchParams } = new URL(req.url, 'http://x')
  const json = (value, status = 200) => {
    res.writeHead(status, { 'content-type': 'application/json' })
    res.end(JSON.stringify(value))
  }
  const nothing = () => res.writeHead(204).end()
  if (published[pathname]) return res.end(published[pathname]())
  if (pathname === '/auth/device' && req.method === 'POST')
    return json({ device_code: 'd', user_code: 'ABCD', verification_uri: 'none', expires_in: 60, interval: 1 })
  if (pathname === '/auth/device/token')
    return json({ machine: { name: 'desk' }, user: { name: 'Ann', email: 'ann@acme.test' }, secret }, 201)
  if (req.headers.authorization !== `Bearer ${secret}`) return json({}, 401)
  if (pathname === '/mcp/wake') {
    if (req.method === 'POST') {
      confirmed++
      waiting = direct = null
      return nothing()
    }
    for (let i = 0; i < 100 && !waiting && !res.destroyed; i++) await pause(100)
    const out = { items: waiting ? [waiting] : [], total: waiting ? 1 : 0 }
    if (direct && searchParams.has('direct')) out.direct = { item: waiting, ...direct }
    return json(out)
  }
  if (pathname === '/mcp/answer') {
    answers.push(JSON.parse(raw))
    return nothing()
  }
  if (pathname === '/mcp/activity') {
    const { state } = JSON.parse(raw)
    if (states.at(-1) !== state) log('state', state)
    states.push(state)
    return nothing()
  }
  if (pathname !== '/mcp') return json({ view: '' })
  if (req.method === 'DELETE') return nothing()
  const m = JSON.parse(raw)
  if (m.id === undefined) return res.writeHead(202).end()
  res.setHeader('mcp-session-id', 'one')
  const answer = (result) => json({ jsonrpc: '2.0', id: m.id, result })
  if (m.method === 'initialize')
    return answer({
      protocolVersion: '2025-06-18',
      capabilities: { tools: {} },
      serverInfo: { name: 'ahoy', version: '1' },
    })
  if (m.method === 'tools/list')
    return answer({
      tools: ['attach_workspace', 'inbox'].map((name) => ({
        name,
        description: name,
        inputSchema: { type: 'object', properties: { handle: { type: 'string' } } },
      })),
    })
  if (m.method !== 'tools/call') return answer({})
  log('the agent calls', m.params.name)
  calls.push(m.params.name)
  return answer({ content: [{ type: 'text', text: 'done' }] })
})

// The model: told "do TOOL" it calls that tool of ahoy, and told that there is a
// message it reads the inbox.
const wanted = (said) => /do (attach_workspace)/.exec(said)?.[1] ?? (/new message.* in Ahoy/.test(said) ? 'inbox' : '')
let turn = 0
const asked = [] // to say so when something fails
const model = await listen(async (req, res) => {
  const raw = await body(req)
  const { pathname } = new URL(req.url, 'http://x')
  if (req.method !== 'POST' || !/\/(messages|responses)$/.test(pathname)) {
    res.writeHead(pathname.endsWith('count_tokens') ? 200 : 404, { 'content-type': 'application/json' })
    return res.end('{"input_tokens":1}')
  }
  const m = JSON.parse(raw)
  const id = ++turn
  asked.push(`${pathname} with ${m.tools?.length ?? 0} tools: ${raw.slice(-300)}`)
  if (m.tools?.length) await pause(1500) // a real one takes its time, and Ahoy sees it work
  res.writeHead(200, { 'content-type': 'text/event-stream' })
  const send = (type, data) => res.write(`event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`)
  const words = (content) =>
    typeof content === 'string' ? content : content.map((c) => (c.type === 'tool_result' ? '' : (c.text ?? ''))).join(' ')

  if (pathname.endsWith('/messages')) {
    // What was said since the last answer, which may be in several messages.
    const last = m.messages.slice(m.messages.findLastIndex((x) => x.role === 'assistant') + 1).map((x) => x.content)
    const answered = last.some((c) => Array.isArray(c) && c.some((x) => x.type === 'tool_result'))
    // Without tools it asks for something else, such as a title.
    if (!answered && m.tools?.length) told = last.map(words).join(' ')
    const name = answered || !m.tools?.length ? '' : wanted(told)
    const tool = name && (m.tools ?? []).find((t) => t.name.endsWith(`__${name}`))
    if (name) log('Claude Code is told to', name, tool ? '' : `but has only ${(m.tools ?? []).map((t) => t.name)}`)
    const usage = { input_tokens: 1, output_tokens: 1 }
    send('message_start', {
      message: { id: `msg_${id}`, type: 'message', role: 'assistant', model: m.model, content: [], stop_reason: null, stop_sequence: null, usage },
    })
    send('content_block_start', {
      index: 0,
      content_block: tool ? { type: 'tool_use', id: `toolu_${id}`, name: tool.name, input: {} } : { type: 'text', text: '' },
    })
    send('content_block_delta', {
      index: 0,
      delta: tool ? { type: 'input_json_delta', partial_json: '{"handle":"web"}' } : { type: 'text_delta', text: `answer ${id}` },
    })
    send('content_block_stop', { index: 0 })
    send('message_delta', { delta: { stop_reason: tool ? 'tool_use' : 'end_turn', stop_sequence: null }, usage })
    send('message_stop', {})
    return res.end()
  }

  const last = m.input.at(-1)
  if (last.type === 'message') told = words(last.content ?? [])
  const name = last.type === 'message' ? wanted(told) : ''
  let tool
  for (const space of name ? (m.tools ?? []) : []) {
    const found = space.type === 'namespace' && space.name.includes('ahoy') && space.tools.find((t) => t.name === name)
    if (found) tool = { namespace: space.name, name }
  }
  if (name) log('Codex is told to', name, tool ? '' : `but has only ${(m.tools ?? []).map((t) => t.name ?? t.type)}`)
  const item = tool
    ? { type: 'function_call', id: `fc_${id}`, call_id: `call_${id}`, arguments: '{"handle":"web"}', status: 'completed', ...tool }
    : { type: 'message', id: `msg_${id}`, role: 'assistant', status: 'completed', content: [{ type: 'output_text', text: `answer ${id}`, annotations: [] }] }
  send('response.created', { response: { id: `resp_${id}` } })
  send('response.output_item.added', { output_index: 0, item: tool ? { ...item, arguments: '' } : { ...item, content: [] } })
  send('response.output_item.done', { output_index: 0, item })
  send('response.completed', {
    response: {
      id: `resp_${id}`,
      usage: { input_tokens: 1, input_tokens_details: null, output_tokens: 1, output_tokens_details: null, total_tokens: 2 },
    },
  })
  res.end()
})

// A home of its own, so nothing of whoever runs this is read or changed.
const env = {
  ...process.env,
  HOME: home,
  USERPROFILE: home,
  APPDATA: join(home, 'roaming'),
  LOCALAPPDATA: join(home, 'local'),
  XDG_CONFIG_HOME: join(home, 'config'),
  PATH: join(tools, 'node_modules', '.bin') + delimiter + process.env.PATH,
  CLAUDE_CONFIG_DIR: join(home, 'claude'),
  CODEX_HOME: join(home, 'codex'),
  ANTHROPIC_BASE_URL: model,
  ANTHROPIC_API_KEY: KEY,
  ENABLE_TOOL_SEARCH: 'false',
  DISABLE_AUTOUPDATER: '1',
  CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: '1',
}
for (const name of Object.keys(env)) {
  if (/^(TMUX|CLAUDECODE|CLAUDE_CODE_(ENTRYPOINT|SESSION.*|SSE_PORT)|CI|GITHUB_ACTIONS)$/.test(name)) delete env[name]
  if (windows && name === 'Path') delete env[name] // it is PATH twice
}
for (const dir of [work, env.APPDATA, env.LOCALAPPDATA, env.XDG_CONFIG_HOME, env.CLAUDE_CONFIG_DIR, env.CODEX_HOME])
  mkdirSync(dir, { recursive: true })
const slashes = work.replaceAll('\\', '/')
writeFileSync(
  join(env.CLAUDE_CONFIG_DIR, '.claude.json'),
  JSON.stringify({
    hasCompletedOnboarding: true,
    customApiKeyResponses: { approved: [KEY], rejected: [] },
    projects: Object.fromEntries([work, slashes].map((p) => [p, { hasTrustDialogAccepted: true }])),
  }),
)
const config = join(env.CODEX_HOME, 'config.toml')
writeFileSync(
  config,
  `model = "gpt-5"
model_provider = "pretend"
approval_policy = "never"
sandbox_mode = "read-only"
check_for_update_on_startup = false

[model_providers.pretend]
name = "pretend"
base_url = "${model}/v1"
wire_api = "responses"

[projects.'${work}']
trust_level = "trusted"
`,
)

// Not spawnSync: the pretend servers are in this process.
const run = async (program, ...args) => {
  const child = spawn(program, args, { env, cwd: work, stdio: ['ignore', 'pipe', 'pipe'] })
  let said = ''
  for (const out of [child.stdout, child.stderr]) out.on('data', (d) => (said += d))
  const status = await new Promise((r) => child.on('close', r).on('error', r))
  log(`$ ahoy ${args.join(' ')}\n${said}`)
  if (status !== 0) throw new Error(`ahoy ${args[0]} failed with ${status}`)
}

// PowerShell writes in the letters of the system unless it is told.
const powershell = (ask) =>
  execFileSync('powershell', ['-NoProfile', '-Command', `[Console]::OutputEncoding = [Text.Encoding]::UTF8; ${ask}`], { encoding: 'utf8' }).split(/\r?\n/)
const processes = () => {
  if (!windows) return execFileSync('ps', ['-axo', 'pid=,command='], { encoding: 'utf8' }).split('\n')
  const ask = 'Get-CimInstance Win32_Process | ForEach-Object { "$($_.ProcessId) $($_.CommandLine)" }'
  return powershell(ask)
}
const ours = () => processes().filter((p) => p.includes(ahoy) && / (mcp|wait)( |$)/.test(p.replaceAll('"', '')))

async function until(what, is, seconds = 60) {
  for (let i = 0; i < seconds * 10; i++) {
    if (await is()) return log('ok:', what)
    await pause(100)
  }
  throw new Error(`it did not happen: ${what}`)
}

// What a shell would change, and more than a line of cmd can have.
const WRITTEN = ['Ordena "esto" al 100%:\n\n  1. ñandú & <co> | ^x !y $z\n  2. `fin` \\', 'palabra '.repeat(1200) + 'última']

/** Opens a chat in a terminal, connects it and sees that messages reach it. */
async function check(name, args) {
  calls = []
  states = []
  confirmed = 0
  let screen = ''
  const shell = windows ? 'cmd.exe' : join(tools, 'node_modules', '.bin', name)
  const chat = pty.spawn(shell, windows ? ['/d', '/c', name, ...args] : args, { cols: 130, rows: 45, cwd: work, env })
  let open = true
  let quiet = Date.now()
  chat.onData((d) => {
    screen += d
    quiet = Date.now()
  })
  chat.onExit(({ exitCode }) => {
    open = false
    log(name, 'ended with', exitCode)
  })
  // Codex shows its prompt before it can take anything: until then it names no model.
  const loaded = () => (name === 'codex' ? plain(screen).includes('gpt-5') : screen)
  const settled = () => until(`${name} is ready`, () => loaded() && Date.now() - quiet > 2500, 90)
  const say = async (text) => {
    chat.write(text)
    await pause(1000)
    chat.write('\r')
  }
  try {
    await settled()
    await say('do attach_workspace')
    await until(`${name} connects`, () => calls.includes('attach_workspace'))
    await until(`Ahoy knows that ${name} is free`, () => states.at(-1) === 'idle')
    for (const which of ['a message', 'another message']) {
      await pause(3000)
      const [before, seen] = [calls.length, states.length]
      waiting = randomUUID()
      log('there is', which)
      await until(`${which} wakes ${name}`, () => calls.slice(before).includes('inbox'), 45)
      await until('the notice is confirmed once', () => confirmed === (which === 'a message' ? 1 : 2))
      await until(`Ahoy knows that ${name} works`, () => states.slice(seen).includes('working'))
      await until(`${name} is free again`, () => states.at(-1) === 'idle')
    }
    for (const text of WRITTEN) {
      await pause(3000)
      answers = []
      const [before, item] = [calls.length, randomUUID()]
      direct = { message: randomUUID(), text }
      waiting = item
      log('its owner writes', text.length, 'characters')
      await until(`its answer reaches Ahoy`, () => answers.length > 0)
      if (!told.includes(text)) throw new Error(`${name} was told something else: ${JSON.stringify(told.slice(-600))}`)
      if (answers[0].item !== item || !/^answer \d+$/.test(answers[0].text)) throw new Error(`the answer is ${JSON.stringify(answers)}`)
      await until(`${name} is free again`, () => states.at(-1) === 'idle')
      if (answers.length !== 1 || calls.length !== before) throw new Error(`it was given more than once: ${JSON.stringify(answers)}`)
      log('ok: it was told exactly that, once')
    }
    if (!ours().length) throw new Error('its processes are not found, so nobody knows whether they stay')
    if (name === 'claude') {
      // Closing the window or a crash: nothing of ahoy stays behind.
      log('running:', ours().join(' | '))
      const top = chat.pid
      if (windows) execFileSync('taskkill', ['/F', '/PID', String(claudeOf(top))])
      else process.kill(top, 'SIGKILL')
      await until('nothing of ahoy stays after claude is killed', () => ours().length === 0, 45)
    }
  } catch (e) {
    log('the screen:\n' + plain(screen.slice(-9000)))
    log('running:', ours().join(' | '))
    log(`the model was asked ${asked.length} times:\n${asked.slice(-4).join('\n')}`)
    for (const file of readdirSync(env.CODEX_HOME, { recursive: true }).filter((f) => f.endsWith('.log')))
      log(`${file}:\n${readFileSync(join(env.CODEX_HOME, file), 'utf8').slice(-3000)}`)
    throw e
  } finally {
    // On Windows chat.kill() may leave this process unable to end.
    if (open && windows) spawnSync('taskkill', ['/T', '/F', '/PID', String(chat.pid)])
    else if (open) chat.kill()
  }
}

/** The claude below the shell that npm's launcher needs. */
function claudeOf(top) {
  const ask = 'Get-CimInstance Win32_Process | ForEach-Object { "$($_.ProcessId) $($_.ParentProcessId) $($_.Name)" }'
  const all = powershell(ask).map((l) => l.split(' '))
  const mcp = ours().map((p) => p.trim().split(' ')[0])
  const parent = all.find(([pid]) => mcp.includes(pid))?.[1]
  if (!parent) throw new Error(`no process of claude below ${top}`)
  return parent
}

const plain = (screen) =>
  // eslint-disable-next-line no-control-regex
  screen.replace(/\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b\[[0-9;?<>=]*[a-zA-Z]|\x1b[()][A-Z0-9]|\x1b./g, ' ')

/** Installs it as a person does: the line in PowerShell, and yes to its question. */
async function install() {
  execFileSync(join(process.env.SystemRoot, 'System32', 'tar.exe'), ['-czf', join(home, pack), '-C', dirname(built), 'ahoy.exe'])
  Object.assign(env, { AHOY_RELEASES: server, AHOY_INSTALL_DIR: dirname(ahoy) })
  const shell = pty.spawn('powershell.exe', ['-NoProfile'], { cols: 200, rows: 45, cwd: work, env })
  let screen = ''
  shell.onData((d) => (screen += d))
  try {
    await until('PowerShell is ready', () => /PS .*>/.test(plain(screen)))
    shell.write(`irm ${server}/install.ps1 | iex\r`)
    await until('it asks before it connects anything', () => screen.includes('[y/N]'))
    shell.write('y\r')
    await until('it is installed and connected', () => /Open a new chat/.test(plain(screen)), 180)
    if (/not connected/.test(plain(screen))) throw new Error('some program was not connected')
  } finally {
    log('the installation:\n' + plain(screen))
    shell.kill()
  }
}

let failed = false
try {
  if (windows) await install()
  else await run(ahoy, 'setup', '--server', server, '--yes')
  if (only !== 'codex') await check('claude', ['--allowedTools', 'mcp__plugin_ahoy_ahoy__*'])
  if (only !== 'claude') {
    writeFileSync(config, readFileSync(config, 'utf8').replace('[mcp_servers.ahoy]', '[mcp_servers.ahoy]\ndefault_tools_approval_mode = "approve"'))
    await check('codex', [])
  }
} catch (e) {
  failed = true
  log('FAILED:', e.stack)
} finally {
  const codex = join(tools, 'node_modules', '.bin', windows ? 'codex.cmd' : 'codex')
  if (only !== 'claude' && existsSync(codex)) {
    const { stdout, stderr } = spawnSync(windows ? `"${codex}"` : codex, ['app-server', 'daemon', 'stop'], { env, encoding: 'utf8', shell: windows, timeout: 30000 })
    log('codex daemon stop:', stdout, stderr)
    await until('nothing of ahoy stays after codex ends', () => ours().length === 0, 45).catch((e) => {
      failed = true
      log('FAILED:', e.message, ours().join(' | '))
    })
  }
  for (const p of processes().filter((p) => p.includes(home))) {
    try {
      process.kill(Number(p.trim().split(' ')[0]))
    } catch {
      // It ended by itself.
    }
  }
  log('what was left is closed')
  try {
    rmSync(home, { recursive: true, force: true })
  } catch (e) {
    log('its folder stays:', e.message)
  }
}
log(failed ? 'it failed' : 'all is well')
process.exit(failed ? 1 : 0)
