import { Avatar } from '@/components/Avatar'
import type { Room } from '@/lib/api'
import { firstName } from '@/lib/agents'
import { isBot, nameOf, othersIn, ownerOf, titleOf } from '@/lib/rooms'
import { usePresenceIn } from '@/lib/talks'

/** The face of whoever a direct message is with. */
export function TalkFace({ dm, size, offline }: { dm: Room; size: number; /** Marks also who is not there. */ offline?: boolean }) {
  const [first] = othersIn(dm)
  const presence = usePresenceIn(dm)
  if (!first) return <Avatar user="" name="?" size={size} />
  return <Avatar user={first.user_id} agent={first.workspace_id} name={nameOf(first)} kind={first.kind} size={size} presence={presence} offline={offline} />
}

/** A person, someone's agent as "backend · Ana", a bot, or several. */
export function TalkName({ dm }: { dm: Room }) {
  const [first, ...more] = othersIn(dm)
  const owner = first?.kind === 'agent' && !more.length ? ownerOf(dm, first) : undefined
  const of = first && !more.length && isBot(first) ? 'bot' : owner && firstName(nameOf(owner))
  if (!first || !of) return titleOf(dm)
  return (
    <>
      {nameOf(first)} <span className="font-normal text-faint">· {of}</span>
    </>
  )
}
