import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { chooseTheme, currentTheme, startTheme, toggleTheme } from '@/lib/theme'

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
    expect(currentTheme()).toBe('dark')
    expect(document.documentElement).toHaveClass('dark')

    toggleTheme()
    expect(currentTheme()).toBe('light')
    expect(document.documentElement).not.toHaveClass('dark')

    systemPrefers(true)
    expect(currentTheme()).toBe('light')

    chooseTheme(null)
    expect(currentTheme()).toBe('dark')
    expect(document.documentElement).toHaveClass('dark')
  })

  it('is light when the system says nothing', () => {
    systemPrefers(false)
    startTheme()
    expect(currentTheme()).toBe('light')
  })
})
