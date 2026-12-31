import { createContext, useContext } from 'react'

import type { FileInfo } from '@/lib/api'

/** The pictures of the conversation that is open, from the oldest: from one, a person goes to the others. */
export const PicturesAround = createContext<(() => FileInfo[]) | null>(null)

export const usePicturesAround = () => useContext(PicturesAround)
