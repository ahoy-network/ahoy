import type { Invitation } from '@/lib/api'
import { serverPath } from '@/lib/server'

export interface Invite {
  kind: Invitation['kind']
  token: string
}

const KEY = 'ahoy.invite'

/** The token goes in the fragment, which browsers never send to a server. */
export function inviteUrl({ kind, token }: Invite): string {
  return `${window.location.origin}${serverPath('/invite')}#${kind}=${encodeURIComponent(token)}`
}

function parse(fragment: string): Invite | null {
  const params = new URLSearchParams(fragment.replace(/^#/, ''))
  for (const kind of ['link', 'email'] as const) {
    const token = params.get(kind)
    if (token) return { kind, token }
  }
  return null
}

/** The invitation in the address or, back from signing in, the one kept in this tab. */
export function readInvite(hash: string): Invite | null {
  return parse(hash) ?? parse(sessionStorage.getItem(KEY) ?? '')
}

/** Keeps the invitation in this tab while its owner signs in. */
export function keepInvite({ kind, token }: Invite) {
  sessionStorage.setItem(KEY, new URLSearchParams({ [kind]: token }).toString())
}

export const forgetInvite = () => sessionStorage.removeItem(KEY)
