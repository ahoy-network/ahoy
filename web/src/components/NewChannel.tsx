import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'

import { Dialog } from '@/components/Dialog'
import { NewRoomForm } from '@/components/RoomForm'
import { createRoom } from '@/lib/api'
import { roomKeys } from '@/lib/rooms'

/** Creates a channel and opens it. */
export function NewChannel({ onClose }: { onClose: () => void }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const create = useMutation({
    mutationFn: createRoom,
    onSuccess: async (room) => {
      client.setQueryData(roomKeys.detail(room.id), room)
      void client.invalidateQueries({ queryKey: roomKeys.lists })
      await navigate(`/rooms/${room.id}`)
      onClose()
    },
  })
  return (
    <Dialog title="New channel" onClose={onClose}>
      <NewRoomForm
        submitLabel="Create channel"
        pending={create.isPending}
        error={create.error}
        onSubmit={(settings) => create.mutate(settings)}
        onCancel={onClose}
      />
    </Dialog>
  )
}
