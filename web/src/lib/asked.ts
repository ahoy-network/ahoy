import { answerBotAsk, decideConnectorCall, decideToolCall, type BotAsk, type ConnectorCall, type Decision, type ToolCall } from '@/lib/api'
import { inboxKeys } from '@/lib/inbox'

/** Something an agent wants to do outside of Ahoy, for the caller to decide. */
export interface Asked {
  id: string
  at: string
  until: string
  agent: { workspace_id: string; name: string }
  /** What it does, in words. */
  action: string
  /** In what, and its channel when it has one. */
  where: string
  room?: string
  /** Who it is for, outside. */
  customer?: string
  arguments: Record<string, unknown>
  /** It may take something away for good. */
  final: boolean
  /** The caller may say that it need not ask again. */
  always: boolean
  /** The message it was attending to. */
  message?: string
  /** What it takes long to know: the answer comes once it is done. */
  waits: boolean
  /** Decides, and returns what to tell the caller. */
  decide: (decision: Decision) => Promise<string>
  queryKey: readonly string[]
  /** It is for the caller to do with their own hands, in what the bot shares with them. */
  hands?: { text: string; room: string; place: number }
}

const DAY = 24 * 60 * 60 * 1000 // what the server waits for a decision

const inWords = (name: string) =>
  name
    .replace(/([a-z0-9])([A-Z])/g, '$1 $2')
    .replace(/[_.-]+/g, ' ')
    .toLowerCase()

/** What was decided about a call, and what came of it. */
function outcome(call: ConnectorCall): string {
  const what = `${call.tool.replaceAll('_', ' ')} in ${call.connector}`
  switch (call.state) {
    case 'refused':
      return `You did not allow ${what}.`
    case 'done':
      return `Done: ${what}.${call.result ? ` ${call.result}` : ''}`
    case 'failed':
      return `It failed: ${what}. ${call.result ?? ''}`
  }
  return `You approved ${what}, and ${call.connector} did not say whether it was done. Look before you ask again.`
}

export const ofConnector = (c: ConnectorCall): Asked => ({
  id: c.id,
  at: c.created_at,
  until: new Date(Date.parse(c.created_at) + DAY).toISOString(),
  agent: { workspace_id: c.agent.workspace_id, name: c.agent.name || c.agent.handle },
  action: c.tool.replaceAll('_', ' '),
  where: c.connector,
  room: c.room_id,
  customer: c.for && `${c.for} (${c.for_id})`,
  arguments: c.arguments,
  final: false,
  always: Boolean(c.always),
  message: c.attends?.message_id,
  waits: true,
  decide: async (d) => outcome(await decideConnectorCall(c.id, d)),
  queryKey: inboxKeys.calls,
})

export const ofTool = (c: ToolCall): Asked => ({
  id: c.id,
  at: c.created_at,
  until: c.ends_at,
  agent: { workspace_id: c.bot.workspace_id, name: c.bot.name || c.bot.handle },
  action: inWords(c.action),
  where: c.tool,
  arguments: Object.fromEntries(c.arguments.map((a) => [a.name, a.value])),
  final: c.kind === 'delete',
  always: c.always,
  message: c.message_id,
  waits: false,
  decide: async (d) => {
    await decideToolCall(c.id, d)
    const what = `${inWords(c.action)} in ${c.tool}`
    if (!d.approve) return `You did not allow ${what}.`
    return `You approved ${what}. ${c.bot.name || c.bot.handle} does it now, and answers in the conversation.`
  },
  queryKey: inboxKeys.toolCalls,
})

export const ofHands = (a: BotAsk): Asked => {
  const name = a.bot.name || a.bot.handle
  return {
    id: a.id,
    at: a.created_at,
    until: a.ends_at,
    agent: { workspace_id: a.bot.workspace_id, name },
    action: a.text,
    where: name,
    arguments: {},
    final: false,
    always: false,
    message: a.message_id,
    waits: false,
    decide: async (d) => {
      await answerBotAsk(a.id, { done: d.approve, note: d.reason })
      return d.approve ? `You told ${name} that it is done. It goes on in the conversation.` : `You told ${name} that you will not do it.`
    },
    queryKey: inboxKeys.botAsks,
    hands: { text: a.text, room: a.room_id, place: a.place },
  }
}
