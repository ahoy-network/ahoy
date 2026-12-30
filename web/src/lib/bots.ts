import { ApiError, sendPackagePart, startPackage, type BotPackage, type BotRun, type ListedBot } from '@/lib/api'

// Under the keys of the agents, so that a notice about them asks again.
export const botSetupKey = (bot: string) => ['workspaces', 'setup', bot] as const
export const botRunKey = (bot: string) => ['workspaces', 'team', 'run', bot] as const
export const botsKey = ['workspaces', 'team', 'runs'] as const
export const runnerKey = ['workspaces', 'team', 'runner'] as const
export const serverBotsKey = ['workspaces', 'team', 'bots'] as const

const TRIES = 4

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

/** How a bot is, in a word or two. `run` is only for administrators, and missing too in one that Ahoy never ran. */
export function stateOf(run: ListedBot | undefined, online: boolean): string {
  if (!run) return online ? 'On' : 'Off'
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

/** What a bot is doing, in the words of its person in charge. `online` is that it is connected to Ahoy. */
export function sayRun(run: BotRun, online: boolean): string {
  if (run.on && run.runner === 'none') return 'This server has no machine for its bots.'
  if (run.runner === 'silent' && (run.on || run.state !== '')) return 'The machine of the bots does not answer. This was true the last time it did.'
  if (!run.on) return run.current ? 'It is off. Messages wait in its inbox, and it keeps its files.' : 'Turning off. It finishes what it is answering.'
  if (run.missing.length > 0) return 'It is off until you fill in the settings it needs.'
  if (!run.current) return 'Waiting for the machine of the bots.'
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
