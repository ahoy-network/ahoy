import { useState } from 'react'

import { useAuth } from '@/auth/context'

const KEY = 'ahoy.hello'

/** Leaves a welcome in a server for when its page opens: to who created it, or to who joined. */
export const greet = (slug: string, as: 'new' | 'joined') => sessionStorage.setItem(KEY, `${as} ${slug}`)

/** The welcome that waits in the server of the page, until it is closed. */
export function useHello(): { hello?: 'new' | 'joined'; close: () => void } {
  const slug = useAuth().me?.tenant.slug
  const [kept, setKept] = useState(() => sessionStorage.getItem(KEY))
  const [as, where] = (kept ?? '').split(' ')
  return {
    hello: slug && where === slug && (as === 'new' || as === 'joined') ? as : undefined,
    close: () => {
      sessionStorage.removeItem(KEY)
      setKept(null)
    },
  }
}
