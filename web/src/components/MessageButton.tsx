import { useMutation, useQueryClient } from '@tanstack/react-query'
import { MessageSquare } from 'lucide-react'
import { useNavigate } from 'react-router-dom'

import { useAuth } from '@/auth/context'
import { FormError } from '@/components/Field'
import { Button } from '@/components/ui/button'
import { openDM } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { pathOf, roomKeys } from '@/lib/rooms'

/** Goes to the direct message with a person or an agent. */
export function MessageButton({
  to,
  name,
  disabled,
}: {
  to: Parameters<typeof openDM>[0]
  name: string
  disabled?: boolean
}) {
  const { can } = useAuth()
  const client = useQueryClient()
  const navigate = useNavigate()
  const open = useMutation({
    mutationFn: () => openDM(to),
    onSuccess: async (dm) => {
      client.setQueryData(roomKeys.detail(dm.id), dm)
      void client.invalidateQueries({ queryKey: roomKeys.dms })
      await navigate(pathOf(dm))
    },
  })
  if (!can(Permission.MessageSend)) return null
  return (
    <>
      <Button
        variant="outline"
        size="sm"
        aria-label={`Message ${name}`}
        disabled={disabled || open.isPending}
        onClick={() => open.mutate()}
      >
        <MessageSquare aria-hidden />
        Message
      </Button>
      <FormError error={open.error} />
    </>
  )
}
