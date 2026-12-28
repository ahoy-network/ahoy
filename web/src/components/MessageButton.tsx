import type { ReactNode } from 'react'

import { useAuth } from '@/auth/context'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { useOpenDM, type DMWith } from '@/lib/dm'
import { Permission } from '@/lib/permissions'

/** Goes to the direct message with a person or an agent. With `children`, they are what is pressed. */
export function MessageButton({
  to,
  name,
  className,
  children,
}: {
  to: DMWith
  name: string
  className?: string
  children?: ReactNode
}) {
  const { can } = useAuth()
  const open = useOpenDM()
  if (!can(Permission.MessageSend)) return children && <span className="truncate text-[13px] font-medium">{children}</span>
  const press = { 'aria-label': `Message ${name}`, disabled: open.isPending, onClick: () => open.mutate(to) }
  return (
    <>
      {children ? (
        <button type="button" className={className} {...press}>
          {children}
        </button>
      ) : (
        <Button variant="outline" size="sm" className={className} {...press}>
          Message
        </Button>
      )}
      <FormError error={open.error} />
    </>
  )
}
