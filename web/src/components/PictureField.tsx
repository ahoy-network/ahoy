import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type ReactNode } from 'react'

import { FormError } from '@/components/Field'
import { MascotDialog } from '@/components/MascotDialog'
import { Button } from '@/components/ui/button'
import { removePicture, setPicture } from '@/lib/api'
import { picturesKey, shrink, usePicture, type PictureKind } from '@/lib/pictures'

const PATH: Record<PictureKind, (id: string) => string> = {
  person: () => '/api/v1/people/me/picture',
  agent: (id) => `/api/v1/workspaces/${id}/picture`,
  team: () => '/api/v1/team/picture',
}

interface Props {
  kind: PictureKind
  id: string
  label: string
  /** How the agent is called, which may have a mascot instead. */
  agent?: string
  children: ReactNode
}

/** Shows a picture, as its children draw it, and changes it at once. */
export function PictureField({ kind, id, label, agent, children }: Props) {
  const client = useQueryClient()
  const file = useRef<HTMLInputElement>(null)
  const has = !!usePicture(kind, id)
  const [making, setMaking] = useState(false)
  const path = PATH[kind](id)
  const change = useMutation({
    mutationFn: async (chosen: File | undefined) => {
      if (chosen) await setPicture(path, await shrink(chosen))
      else await removePicture(path)
    },
    onSuccess: () => client.invalidateQueries({ queryKey: picturesKey }),
  })
  return (
    <div className="flex items-center gap-4">
      {children}
      <div className="min-w-0 space-y-1.5">
        <div className="flex flex-wrap gap-2">
          {agent && (
            <Button type="button" variant="outline" size="sm" disabled={change.isPending} onClick={() => setMaking(true)}>
              {has ? 'Use a mascot' : 'Edit mascot'}
            </Button>
          )}
          <Button
            type="button"
            variant="outline"
            size="sm"
            aria-label={`${has ? 'Change' : 'Upload an image'}: ${label}`}
            disabled={change.isPending}
            onClick={() => file.current?.click()}
          >
            {change.isPending ? 'Saving…' : has ? 'Change' : 'Upload an image'}
          </Button>
          {has && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              aria-label={`Remove: ${label}`}
              disabled={change.isPending}
              onClick={() => change.mutate(undefined)}
            >
              Remove
            </Button>
          )}
        </div>
        <input
          ref={file}
          type="file"
          hidden
          accept="image/png,image/jpeg,image/webp"
          aria-label={`${label}: file`}
          onChange={(e) => {
            const chosen = e.target.files?.[0]
            e.target.value = '' // so that choosing the same file again counts
            if (chosen) change.mutate(chosen)
          }}
        />
        <FormError error={change.error} />
        {agent && making && <MascotDialog agent={id} name={agent} onClose={() => setMaking(false)} />}
      </div>
    </div>
  )
}
