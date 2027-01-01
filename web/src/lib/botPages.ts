import { useQueries, useQuery } from '@tanstack/react-query'

import { useAuth } from '@/auth/context'
import { fetchBotSetup, fetchEveryMember, openBotPage, type BotPage, type ProgramKind, type Room } from '@/lib/api'
import { botSetupKey } from '@/lib/bots'
import { Permission } from '@/lib/permissions'
import { isBot, nameOf, roomKeys } from '@/lib/rooms'

/** A page of a bot of the caller's, beside a conversation where that bot is. */
export interface PageBeside {
  bot: string
  /** What its bot is called. */
  of: string
  page: BotPage
}

/** How the address of the conversation names one. */
export const idOfPage = (p: PageBeside) => `bot/${p.bot}/${p.page.id}`

/** The pages of the caller's own bots in a conversation, and whether they are not known yet. Nobody else has them. */
export function usePagesBeside(room: Room): { pages: PageBeside[]; loading: boolean } {
  const { me, can } = useAuth()
  const members = useQuery({ queryKey: roomKeys.everyMember(room.id), queryFn: () => fetchEveryMember(room.id) })
  const bots = can(Permission.WorkspaceRead) ? (members.data ?? []).filter((m) => isBot(m) && m.user_id === me?.user.id) : []
  const setups = useQueries({
    queries: bots.map((b) => ({ queryKey: botSetupKey(b.workspace_id!), queryFn: () => fetchBotSetup(b.workspace_id!), retry: false })),
  })
  return {
    pages: bots.flatMap((b, i) =>
      (setups[i]?.data?.pages ?? [])
        .filter((page) => page.beside === 'shared' && page.addresses.length > 0)
        .map((page) => ({ bot: b.workspace_id!, of: nameOf(b), page })),
    ),
    loading: members.isLoading || setups.some((s) => s.isLoading),
  }
}

/** Opens a page in a tab or a frame that has that name. Its pass goes in a form, so no address has it. */
export function sendPass(target: string, { address, pass }: { address: string; pass: string }): void {
  const form = document.createElement('form')
  form.method = 'post'
  form.action = address
  form.target = target
  const field = document.createElement('input')
  field.type = 'hidden'
  field.name = 'pass'
  field.value = pass
  form.append(field)
  document.body.append(form)
  form.submit()
  form.remove()
}

/** Opens a page in a tab. */
export async function openInTab(bot: string, page: string, place: number, kind: ProgramKind = 'bot'): Promise<void> {
  // The tab opens with the click: later, the browser would block it.
  const name = `ahoy-page-${bot}-${page}-${place}`
  const tab = window.open('', name)
  if (!tab) throw new Error('The browser did not let the page open. Allow this site to open tabs.')
  try {
    sendPass(name, await openBotPage(bot, page, place, kind))
    tab.opener = null
  } catch (err) {
    tab.close()
    throw err
  }
}
