import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useState } from 'react'
import { BrowserRouter } from 'react-router-dom'

import { AuthProvider } from '@/auth/AuthProvider'
import { ApiError } from '@/lib/api'
import { currentServer, serverPath } from '@/lib/server'
import { Entrance } from '@/pages/Entrance'
import { AppRoutes } from '@/routes'

export default function App() {
  const [client] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: {
            // Asking again does not change a refusal.
            retry: (failures, err) => failures < 3 && !(err instanceof ApiError && err.status < 500),
          },
        },
      }),
  )
  return (
    <QueryClientProvider client={client}>
      <BrowserRouter basename={serverPath('/')}>
        <AuthProvider>
          {currentServer() ? <AppRoutes /> : <Entrance />}
        </AuthProvider>
      </BrowserRouter>
    </QueryClientProvider>
  )
}
