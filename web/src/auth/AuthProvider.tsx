import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useMemo, type ReactNode } from 'react'

import { AuthContext, type AuthState } from '@/auth/context'
import { ApiError, fetchMe, logout as apiLogout } from '@/lib/api'

const ME_KEY = ['me'] as const

export function AuthProvider({ children }: { children: ReactNode }) {
  const client = useQueryClient()
  const query = useQuery({
    queryKey: ME_KEY,
    queryFn: fetchMe,
    retry: false,
    staleTime: 60_000,
  })

  const logout = useCallback(async () => {
    const redirect = await apiLogout()
    client.clear()
    window.location.assign(redirect)
  }, [client])

  const value = useMemo<AuthState>(() => {
    const me = query.data ?? null
    const permissions = new Set(me?.permissions ?? [])
    const outside = query.error instanceof ApiError && query.error.status === 404
    const failed = outside ? 'outside' : 'error'
    // Any other failed check does not end a session known to be good.
    const status =
      me && !outside ? 'authenticated' : query.isPending ? 'loading' : query.isError ? failed : 'anonymous'
    return {
      status,
      me,
      error: query.error,
      can: (permission) => permissions.has(permission),
      logout,
      retry: () => void query.refetch(),
    }
  }, [query, logout])

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
