import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { chooseMode, currentMode, startTheme, toggleMode } from '@/lib/theme'

function systemPrefers(dark: boolean) {
  vi.stubGlobal('matchMedia', (q: string) => ({
    matches: dark && q.includes('dark'),
    addEventListener: () => {},
    removeEventListener: () => {},
  }))
}

describe('theme', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => document.documentElement.classList.remove('dark'))

  it('follows the system until the person chooses', () => {
    systemPrefers(true)
    startTheme()
    expect(currentMode()).toBe('dark')
    expect(document.documentElement).toHaveClass('dark')

    toggleMode()
    expect(currentMode()).toBe('light')
    expect(document.documentElement).not.toHaveClass('dark')

    systemPrefers(true)
    expect(currentMode()).toBe('light')

    chooseMode(null)
    expect(currentMode()).toBe('dark')
    expect(document.documentElement).toHaveClass('dark')
  })

  it('is light when the system says nothing', () => {
    systemPrefers(false)
    startTheme()
    expect(currentMode()).toBe('light')
  })
})
