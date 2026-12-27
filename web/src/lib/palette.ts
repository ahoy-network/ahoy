import { createContext, useContext } from 'react'

/** Opens the "Go to" search from anywhere in the shell. */
export const PaletteContext = createContext<() => void>(() => {})

export const usePalette = () => useContext(PaletteContext)

/** ⌘K on a Mac, Ctrl+K elsewhere. */
export const isPaletteKey = (e: KeyboardEvent) => (e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === 'k'
