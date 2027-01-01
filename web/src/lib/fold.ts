import { createContext, useContext, useState } from 'react'

// The sections of the list that are folded, on this device.
const KEY = 'ahoy.folded'

function folded(): string[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(KEY) ?? '[]')
    return Array.isArray(saved) ? saved.filter((s) => typeof s === 'string') : []
  } catch {
    return []
  }
}

/** Whether a section is folded, and how to change it. */
export function useFold(section: string): [boolean, () => void] {
  const [on, setOn] = useState(() => folded().includes(section))
  const toggle = () => {
    const others = folded().filter((s) => s !== section)
    localStorage.setItem(KEY, JSON.stringify(on ? others : [...others, section]))
    setOn(!on)
  }
  return [on, toggle]
}

/** Whether what asks is in a folded section, which shows only what has something new and what is open. */
export const FoldedContext = createContext(false)
export const useFolded = () => useContext(FoldedContext)
