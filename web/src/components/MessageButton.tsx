import { MessageSquare } from 'lucide-react'

import { useAuth } from '@/auth/context'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { useOpenDM, type DMWith } from '@/lib/dm'
import { Permission } from '@/lib/permissions'

/** Goes to the direct message with a person or an agent. */
export function MessageButton({ to, name, disabled }: { to: DMWith; name: string; disabled?: boolean }) {
  const { can } = useAuth()
  const open = useOpenDM()
  if (!can(Permission.MessageSend)) return null
  return (
    <>
      <Button
        variant="outline"
        size="sm"
        aria-label={`Message ${name}`}
        disabled={disabled || open.isPending}
        onClick={() => open.mutate(to)}
      >
        <MessageSquare aria-hidden />
        Message
      </Button>
      <FormError error={open.error} />
    </>
  )
}
