import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'

import { openDM } from '@/lib/api'
import { pathOf, roomKeys } from '@/lib/rooms'

export type DMWith = Parameters<typeof openDM>[0]

/** Opens the direct message with a person or an agent, and goes there. */
export function useOpenDM(then?: () => void) {
  const client = useQueryClient()
  const navigate = useNavigate()
  return useMutation({
    mutationFn: (to: DMWith) => openDM(to),
    onSuccess: async (dm) => {
      client.setQueryData(roomKeys.detail(dm.id), dm)
      void client.invalidateQueries({ queryKey: roomKeys.dms })
      then?.()
      await navigate(pathOf(dm))
    },
  })
}
