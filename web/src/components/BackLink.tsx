import type { ComponentProps } from 'react'
import { Link } from 'react-router-dom'

import { useGoBack } from '@/lib/back'
import { useNarrow } from '@/lib/media'

interface Props extends Omit<ComponentProps<typeof Link>, 'to' | 'replace'> {
  to: string
  /** It may be under other screens, which are left too. */
  far?: boolean
}

/** Leaves a screen, so that the phone's own way back does not open it again. */
export function BackLink({ to, far, onClick, ...props }: Props) {
  const goBack = useGoBack(to, { far })
  const narrow = useNarrow()
  return (
    <Link
      {...props}
      to={to}
      replace={narrow}
      onClick={(e) => {
        onClick?.(e)
        goBack(e)
      }}
    />
  )
}
