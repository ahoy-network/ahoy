// A translator: it goes between `ahoy bot` and a program that takes messages in
// the middle of a turn in a way of its own. Everything else passes as it is.
//
//   ahoy bot -- node translate.mjs COMMAND [ARGUMENTS]
//
// This one is for a program that says {"rness": {"steer": true}} in the _meta of
// its agentCapabilities, takes _rness/steer, and answers {"steered": true}. For
// another program, change the three functions that follow.
import { spawn } from 'node:child_process'
import { createInterface } from 'node:readline'

/** Whether the program takes messages in a turn, from its answer to initialize. */
const canSteer = (hello) => hello.agentCapabilities?._meta?.rness?.steer === true

/** What ahoy asks, as the program takes it. */
const toProgram = ({ sessionId, prompt }) => ({ method: '_rness/steer', params: { sessionId, prompt } })

/**
 * What the program answered, as ahoy takes it. Say injected only when the
 * message is in the turn: with promptRequired ahoy keeps it for the next one.
 */
const toAhoy = (result) => (result?.steered ? { outcome: 'injected' } : { outcome: 'promptRequired', reason: 'noRunningTurn' })

// --- From here on it is the same for any program ---

const [command, ...args] = process.argv.slice(2)
if (!command) {
  console.error('usage: node translate.mjs COMMAND [ARGUMENTS]')
  process.exit(2)
}
const program = spawn(command, args, { stdio: ['pipe', 'pipe', 'inherit'] })
const waiting = new Map() // what to do with the answer to each request, by its id

const send = (to, message) => to.write(JSON.stringify(message) + '\n')
function read(line) {
  try {
    return JSON.parse(line)
  } catch {
    return undefined // not a message: it passes as it is
  }
}

createInterface({ input: process.stdin })
  .on('line', (line) => {
    const m = read(line)
    if (m?.method === 'initialize') {
      waiting.set(m.id, (result) => ({ ...result, _meta: { ...result._meta, steering: { supported: canSteer(result) } } }))
    } else if (m?.method === '_session/steering') {
      waiting.set(m.id, toAhoy)
      return send(program.stdin, { jsonrpc: '2.0', id: m.id, ...toProgram(m.params ?? {}) })
    }
    program.stdin.write(line + '\n')
  })
  .on('close', () => program.stdin.end())

createInterface({ input: program.stdout }).on('line', (line) => {
  const m = read(line)
  const translate = m && !m.method && waiting.get(m.id)
  if (!translate) return process.stdout.write(line + '\n')
  waiting.delete(m.id)
  send(process.stdout, m.error ? m : { ...m, result: translate(m.result ?? {}) })
})

program.stdin.on('error', () => {}) // it ended, which is told below
program.on('error', (e) => {
  console.error(e.message)
  process.exit(1)
})
program.on('close', (code) => process.exit(code ?? 1))
for (const signal of ['SIGTERM', 'SIGINT']) process.on(signal, () => program.kill(signal))
