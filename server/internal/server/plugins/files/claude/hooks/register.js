// Tells Ahoy which chat this is and what the agent is doing, and starts a turn
// when there is something to wake it for. It never sees what the messages say.
import { atom, read, update } from 'claude-code'

const SERVER = 'plugin:ahoy:ahoy'
const TOOLS = 'mcp__plugin_ahoy_ahoy__'
const DOING = { busy: 'working', waiting: 'waiting', idle: 'idle' }
const AGAIN = 2000
const LATER = 15000
const ALIVE = 25000

// Which chat this is. The variable outlives /clear, which changes the id of the
// session and empties the state; the state outlives a reload of the plugin.
const kept = atom({ plugin: 'ahoy', key: 'chat' }, '')
let chat = ''
let doing = ''
let saying = Promise.resolve() // what was said last of what the agent is doing
let refused = false // Claude Code did not take the last notice
let taken = Promise.resolve() // settles once the last notice is
let take = () => {}
let owed = false // a notice is on its way
let told = [] // what the agent was told of and Ahoy does not know yet

async function keep($) {
  chat = chat || (await read($, kept).catch(() => '')) || crypto.randomUUID()
  await update($, kept, () => chat).catch(() => {})
}

async function ask($, more) {
  const res = await $.mcp.call(SERVER, 'ahoy_chat', { chat, ...more }, { asApp: true })
  if (res.isError) throw new Error('Ahoy refused')
  return res.structuredContent ?? JSON.parse(res.content[res.content.length - 1].text)
}

function notice(total) {
  const what = total > 1 ? total + ' new messages' : 'a new message'
  return `You have ${what} in Ahoy. Read your inbox with the ahoy inbox tool, answer what needs an answer with send_message, or with prepare_reply what your owner asks you to prepare, and acknowledge what you dealt with.`
}

// One after the other: the last one said is the one that holds.
function say($, state) {
  doing = state
  saying = saying.then(() => ask($, { state })).catch(() => {})
}

function settle() {
  refused = false
  owed = false
  take()
}

// After an interruption Claude Code takes no prompt until the person writes. When
// that turn ends it asks again, because the agent may have read its inbox.
async function wake($, found) {
  if (!owed) taken = new Promise((resolve) => (take = resolve))
  owed = true
  let why = ''
  try {
    why = (await $.prompt.submit({ text: notice(found.total) }))?.drop ?? ''
  } catch (err) {
    why = String(err?.message ?? err)
  }
  if (why) {
    refused = true
    return
  }
  told = found.items
  settle()
}

async function listen($) {
  for (;;) {
    try {
      if (owed) {
        await ask($, {})
        await Promise.race([taken, $.clock.sleep(ALIVE)])
        continue
      }
      await saying
      const sent = told
      const found = await ask($, { wait: true, told: sent, state: doing || undefined })
      if (told === sent) told = []
      if (found.total > 0) wake($, found)
      else await $.clock.sleep(AGAIN)
    } catch {
      await $.clock.sleep(LATER)
    }
  }
}

export function register(on) {
  on('session.start', async ($, e, next) => {
    await keep($)
    // A run of a script would not end while something listens.
    if (e.isInteractive) $.clock.after(0, () => void listen($))
    return next(e)
  })
  on('classic.SessionStart', { source: ['clear', 'resume', 'fork'] }, async ($, e, next) => {
    await keep($)
    return next(e)
  })
  on('tool.call', async ($, e, next) => {
    if (e.tool.startsWith(TOOLS)) await ask($, {}).catch(() => {})
    return next(e)
  })
  on('session.state', async ($, e, next) => {
    const state = DOING[e.status]
    if (state) say($, state)
    return next(e)
  })
  on('turn.complete', async ($, e, next) => {
    if (refused) settle()
    return next(e)
  })
}
