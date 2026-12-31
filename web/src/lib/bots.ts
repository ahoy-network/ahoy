import { useQuery } from '@tanstack/react-query'

import { ApiError, fetchRunners, sendPackagePart, startPackage, type BotPackage, type BotRun, type BotRunner, type ListedBot, type ProgramKind } from '@/lib/api'

// Under the keys of the agents, so that a notice about them asks again.
export const botSetupKey = (bot: string) => ['workspaces', 'setup', bot] as const
export const botRunKey = (bot: string) => ['workspaces', 'team', 'run', bot] as const
export const botsKey = ['workspaces', 'team', 'runs'] as const
export const runnersKey = ['workspaces', 'team', 'runners'] as const
export const serverBotsKey = ['workspaces', 'team', 'bots'] as const

const TRIES = 4

/** The machines where the bots of the server run, for whoever administers it. */
export const useRunners = () => useQuery({ queryKey: runnersKey, queryFn: fetchRunners, refetchInterval: 10_000 })

/** Uploads the zip of a bot. It fails with what is wrong with it, in the words of the server. */
export async function uploadPackage(file: File, onProgress: (done: number) => void): Promise<BotPackage> {
  let up = await startPackage(file.size)
  for (let failures = 0; !up.ready;) {
    try {
      up = await sendPackagePart(up.id, up.received, file.slice(up.received, up.received + up.part_bytes, 'application/octet-stream'))
      failures = 0
      onProgress(up.received / file.size)
    } catch (err) {
      if ((err instanceof ApiError && err.status < 500) || ++failures === TRIES) throw err
      await new Promise((done) => setTimeout(done, 300 * 2 ** failures))
    }
  }
  return up
}

export const machineOption = (m: BotRunner) => ({ value: m.id, label: m.name, hint: sayMachine(m) })

export function sayMachine(m: BotRunner): string {
  if (m.state === 'silent') return m.seen_at ? `It does not answer since ${new Date(m.seen_at).toLocaleString()}` : 'Waiting for it to connect'
  return `${((m.memory_mb ?? 0) / 1024).toFixed(1)} GB of memory · ${m.cpus} CPUs`
}

/** The machine of a bot or a connector: its own or, when it has none, the only one there is, which it takes when it is turned on. */
export const machineOf = (run: ListedBot, machines: BotRunner[]): BotRunner | undefined =>
  machines.find((m) => m.id === run.runner_id) ?? (machines.length === 1 ? machines[0] : undefined)

/**
 * Where a bot or a connector runs. `run` is missing in one that Ahoy does not run: ask only once they are known. `online` is
 * that it is connected to Ahoy: one that was never turned on here, and is, runs somewhere else.
 */
export function sayPlace(run: ListedBot | undefined, machines: BotRunner[], online: boolean): string {
  if (!run || (online && !run.on && !run.runner_id)) return 'Runs outside Ahoy'
  const machine = machineOf(run, machines)
  if (!machine) return machines.length > 0 ? 'No machine chosen' : 'No machine to run on'
  const silent = machine.state === 'silent' && (machine.seen_at ? ', which does not answer' : ', which has not connected yet')
  return `Runs on ${machine.name}${silent || ''}`
}

/** How a bot is, in a word or two. `run` is only for administrators, and missing too in one without a package. */
export function stateOf(run: ListedBot | undefined, online: boolean): string {
  if (!run || (!run.on && !run.runner_id)) return online ? 'On' : 'Off'
  if (!run.on) return 'Off'
  switch (run.state) {
    case 'building':
      return online ? 'On, and preparing a new version' : 'Preparing'
    case 'failed':
      return online ? 'On, but its new version does not work' : 'It does not work'
    case 'running':
      return 'On'
    case '':
      return 'Waiting for the machine'
    default:
      return 'Starting'
  }
}

const gigabytes = (mb: number) => `${(mb / 1024).toFixed(1)} GB`

/** What to know before turning one on: that what is on in its machine could use more memory than there is. */
export function crowded(id: string, programs: ListedBot[], machines: BotRunner[]): string | undefined {
  const it = programs.find((p) => p.id === id)
  const machine = it && machineOf(it, machines)
  if (!it || !machine?.memory_mb) return undefined
  const used = programs.filter((p) => p.on && p.id !== id && p.runner_id === machine.id).reduce((sum, p) => sum + p.memory_mb, 0)
  if (used + it.memory_mb <= machine.memory_mb) return undefined
  return `${machine.name} has ${gigabytes(machine.memory_mb)} of memory. This may use up to ${gigabytes(it.memory_mb)}, and what is on there up to ${gigabytes(used)}. If they need it all at once, some of them stop.`
}

/** What a bot or a connector is doing, in the words of its person in charge. `online` is that it is connected to Ahoy. */
export function sayRun(run: BotRun, online: boolean, kind: ProgramKind = 'bot'): string {
  const waits = kind === 'bot' ? 'Messages wait in its inbox' : 'What is written for outside waits'
  if (run.on && run.runner === 'none') return 'This server has no machine to run it.'
  if (run.runner === 'silent' && (run.on || run.state !== '')) return 'The machine where it runs does not answer. This was true the last time it did.'
  if (!run.on && run.state === '') return `It is off. ${waits}.`
  if (!run.on) return run.current ? `It is off. ${waits}, and it keeps its files.` : kind === 'bot' ? 'Turning off. It finishes what it is answering.' : 'Turning off.'
  if (run.missing.length > 0) return 'It is off until you fill in the settings it needs.'
  if (!run.current) return 'Waiting for the machine where it runs.'
  const some = run.environments > 1 && run.up > 0 ? ` ${run.up} of ${run.environments} environments answer.` : ''
  switch (run.state) {
    case 'building':
      return run.serving ? 'Preparing the new version. The one before goes on meanwhile.' : 'Preparing it. The first time takes a few minutes.'
    case 'failed':
      return run.serving ? `The new version does not work, and the one before goes on.${some}` : 'It does not work. It is tried again from time to time.'
    case 'running':
      return online ? `It is on.${some}` : 'It is running, but it is not connected to Ahoy yet.'
    default:
      return `Starting.${some}`
  }
}
