import { Outlet } from 'react-router-dom'

import { Sidebar } from '@/components/Sidebar'
import { useLive } from '@/live/context'

export function AppShell() {
  const { lost } = useLive()

  return (
    <div className="flex h-screen">
      <Sidebar />
      <main className="flex min-w-0 flex-1 flex-col [--ring:var(--bg-main)]">
        {lost && (
          <p role="status" className="border-b bg-attention-soft px-4 py-2 text-sm text-attention">
            Connection lost. Reconnecting…
          </p>
        )}
        <div className="min-h-0 flex-1 overflow-y-auto">
          <Outlet />
        </div>
      </main>
    </div>
  )
}
