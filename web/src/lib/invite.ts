import { serverPath } from '@/lib/server'

/** 'link' and 'email' open a channel; 'join', a link, and 'server', an email, open a server. */
const KINDS = ['link', 'email', 'join', 'server'] as const

export interface Invite {
  kind: (typeof KINDS)[number]
  token: string
}

const KEY = 'ahoy.invite'

/** The token goes in the fragment, which browsers never send to a server. */
export function inviteUrl({ kind, token }: Invite): string {
  // Whoever is invited to a server is not in it yet.
  const path = kind === 'join' || kind === 'server' ? '/invite' : serverPath('/invite')
  return `${window.location.origin}${path}#${kind}=${encodeURIComponent(token)}`
}

function parse(fragment: string): Invite | null {
  const params = new URLSearchParams(fragment.replace(/^#/, ''))
  for (const kind of KINDS) {
    const token = params.get(kind)
    if (token) return { kind, token }
  }
  return null
}

/** The invitation in a whole link that someone pasted. Only its token is used, never its address. */
export const inviteIn = (link: string): Invite | null => parse(link.slice(link.indexOf('#') + 1))

/** The invitation in the address or, back from signing in, the one kept in this tab. */
export function readInvite(hash: string): Invite | null {
  return parse(hash) ?? parse(sessionStorage.getItem(KEY) ?? '')
}

/** Keeps the invitation in this tab while its owner signs in. */
export function keepInvite({ kind, token }: Invite) {
  sessionStorage.setItem(KEY, new URLSearchParams({ [kind]: token }).toString())
}

export const forgetInvite = () => sessionStorage.removeItem(KEY)
