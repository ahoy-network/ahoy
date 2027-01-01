import { Bot, Hash, Plus, SquarePen } from 'lucide-react'
import { useState } from 'react'

import { useAuth } from '@/auth/context'
import { ConnectAgent } from '@/components/ConnectAgent'
import { NewChannel } from '@/components/NewChannel'
import { NewMessage } from '@/components/NewMessage'
import { Menu } from '@/components/ui/menu'
import { Permission } from '@/lib/permissions'

/** Everything the caller may begin, behind one button. With `floating` it is over the end of the list, where the thumb is. */
export function NewMenu({ floating }: { floating?: boolean }) {
  const { can } = useAuth()
  const [asking, setAsking] = useState<'message' | 'channel' | 'agent'>()
  const close = () => setAsking(undefined)
  return (
    <>
      <Menu
        label="New"
        icon={Plus}
        className={
          floating
            ? 'absolute right-4 bottom-[max(calc(var(--bar)+6px),calc(var(--below)+16px))] z-20 size-14 rounded-full finger:size-14 finger:rounded-full bg-primary text-primary-foreground shadow-[0_6px_20px_oklch(0_0_0/0.28)] hover:bg-primary hover:text-primary-foreground active:scale-95 in-data-keyboard:hidden [&_svg]:size-6!'
            : 'size-7 text-faint hover:text-foreground finger:size-10'
        }
        items={[
          ...(can(Permission.MessageSend) ? [{ label: 'New message', icon: SquarePen, onSelect: () => setAsking('message') }] : []),
          // A guest has only the channels they were brought to.
          ...(can(Permission.TeamRead) && can(Permission.RoomWrite)
            ? [{ label: 'New channel', icon: Hash, onSelect: () => setAsking('channel') }]
            : []),
          ...(can(Permission.WorkspaceWrite) ? [{ label: 'Connect an agent', icon: Bot, onSelect: () => setAsking('agent') }] : []),
        ]}
      />
      {asking === 'message' && <NewMessage onClose={close} />}
      {asking === 'channel' && <NewChannel onClose={close} />}
      {asking === 'agent' && <ConnectAgent onClose={close} />}
    </>
  )
}
