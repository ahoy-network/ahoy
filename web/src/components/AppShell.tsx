import { useCallback, useEffect, useState } from 'react'
import { Outlet } from 'react-router-dom'

import { CommandPalette } from '@/components/CommandPalette'
import { Sidebar } from '@/components/Sidebar'
import { isPaletteKey, PaletteContext } from '@/lib/palette'
import { useLive } from '@/live/context'

export function AppShell() {
  const { lost } = useLive()
  const [searching, setSearching] = useState(false)
  const search = useCallback(() => setSearching(true), [])
  const done = useCallback(() => setSearching(false), [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!isPaletteKey(e)) return
      e.preventDefault()
      setSearching((now) => !now)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  return (
    <PaletteContext.Provider value={search}>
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
      {searching && <CommandPalette onClose={done} />}
    </PaletteContext.Provider>
  )
}
