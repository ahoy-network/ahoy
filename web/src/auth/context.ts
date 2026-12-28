import { createContext, useContext } from 'react'

import type { Me } from '@/lib/api'

export interface AuthState {
  /** 'outside' is signed in, but not in the server of this page. */
  status: 'loading' | 'authenticated' | 'anonymous' | 'outside' | 'error'
  me: Me | null
  error: Error | null
  /** True when the signed-in user holds the permission (always false when signed out). */
  can: (permission: string) => boolean
  logout: () => Promise<void>
  retry: () => void
}

export const AuthContext = createContext<AuthState | null>(null)

export function useAuth(): AuthState {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth must be used inside <AuthProvider>')
  return ctx
}
