import { useQuery } from '@tanstack/react-query'
import { useMemo, type ReactNode } from 'react'

import { useAuth } from '@/auth/context'
import { fetchPictures } from '@/lib/api'
import { Permission } from '@/lib/permissions'
import { pictureKey, PicturesContext, picturesKey } from '@/lib/pictures'
import { apiPath } from '@/lib/server'

/** Tells every avatar under it which picture to show. */
export function PicturesProvider({ children }: { children: ReactNode }) {
  const allowed = useAuth().can(Permission.RoomRead)
  const { data } = useQuery({ queryKey: picturesKey, queryFn: fetchPictures, enabled: allowed })
  const value = useMemo(
    () => new Map(data?.map((p) => [pictureKey(p.kind, p.id), p.mascot ?? apiPath(`/api/v1/pictures/${p.kind}/${p.id}?v=${p.version}`)])),
    [data],
  )
  return <PicturesContext.Provider value={value}>{children}</PicturesContext.Provider>
}
