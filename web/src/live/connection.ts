import { apiPath } from '@/lib/server'
import { stream } from '@/live/stream'

export interface LiveEvents {
  /** Anything may have changed: the start of every connection. */
  sync: () => void
  /** The caller's rooms, or who is in them, changed. */
  rooms: () => void
  /** The conversation of a room reached that revision. */
  messages: (room: string, rev: number) => void
  /** What the caller's agents were sent changed. */
  inbox: () => void
  /** The context of a room, or of an agent of the caller, changed. */
  context: () => void
  /** Which agents of the caller are connected changed. */
  agents: () => void
  /** What an agent the caller sees is doing changed. */
  activity: () => void
  /** A profile or a picture of someone changed. */
  people: () => void
  /** Someone opened Ahoy. */
  presence: () => void
  /** The server itself, or who is in it and as what, changed. */
  team: () => void
  /** Whether updates have stopped arriving for a while. */
  lost: (lost: boolean) => void
  /** The server answered, but did not open the stream. */
  refused: () => void
}

/** Listens to the server's notices, while the page is visible, until the returned function is called. */
export function connect(on: LiveEvents): () => void {
  return stream(
    apiPath('/api/v1/stream'),
    {
      sync: () => on.sync(),
      rooms: () => on.rooms(),
      inbox: () => on.inbox(),
      context: () => on.context(),
      agents: () => on.agents(),
      activity: () => on.activity(),
      people: () => on.people(),
      presence: () => on.presence(),
      team: () => on.team(),
      messages: (data) => {
        const { room_id, rev } = JSON.parse(data) as { room_id: string; rev: number }
        on.messages(room_id, rev)
      },
    },
    { lost: (lost) => on.lost(lost), refused: () => on.refused() },
  )
}
