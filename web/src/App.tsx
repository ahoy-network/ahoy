import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useState } from 'react'

import { AuthProvider } from '@/auth/AuthProvider'
import { MovingRouter } from '@/components/MovingRouter'
import { ApiError } from '@/lib/api'
import { keepQueries } from '@/lib/seen'
import { currentServer, serverPath } from '@/lib/server'
import { Entrance } from '@/pages/Entrance'
import { AppRoutes } from '@/routes'

export default function App() {
  const [client] = useState(() => {
    const made = new QueryClient({
      defaultOptions: {
        queries: {
          // Asking again does not change a refusal.
          retry: (failures, err) => failures < 3 && !(err instanceof ApiError && err.status < 500),
        },
      },
    })
    keepQueries(made)
    return made
  })
  return (
    <QueryClientProvider client={client}>
      <MovingRouter basename={serverPath('/')}>
        <AuthProvider>
          {currentServer() ? <AppRoutes /> : <Entrance />}
        </AuthProvider>
      </MovingRouter>
    </QueryClientProvider>
  )
}
