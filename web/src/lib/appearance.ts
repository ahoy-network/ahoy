import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'

import { fetchAppearance, saveAppearance, type Appearance } from '@/lib/api'
import { showTheme } from '@/lib/theme'

const appearanceKey = ['appearance'] as const

const useAppearance = () => useQuery({ queryKey: appearanceKey, queryFn: fetchAppearance })

/** Paints with the theme the person chose, also when it was on another device. */
export function useThemeHere(): void {
  const theme = useAppearance().data?.theme
  useEffect(() => {
    if (theme !== undefined) showTheme(theme)
  }, [theme])
}

/** Changes the theme at once, and goes back when the server does not take it. */
export function useChooseTheme() {
  const client = useQueryClient()
  return useMutation({
    // One after another, so the last one chosen is the one that stays.
    scope: { id: 'appearance' },
    mutationFn: (theme: string) => saveAppearance({ theme }),
    onMutate: async (theme) => {
      await client.cancelQueries({ queryKey: appearanceKey })
      const before = client.getQueryData<Appearance>(appearanceKey)
      client.setQueryData<Appearance>(appearanceKey, { theme })
      return { before }
    },
    onError: (_error, _theme, context) => {
      client.setQueryData<Appearance>(appearanceKey, context?.before ?? { theme: '' })
      void client.invalidateQueries({ queryKey: appearanceKey })
    },
  })
}
