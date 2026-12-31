import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { showTheme } from '@/lib/theme'
import { json, makeMe, mockFetch, renderApp } from '@/test/utils'

const painted = () => document.documentElement.style.getPropertyValue('--bg-main')

function serve(theme: string, save: () => Response = () => new Response(null, { status: 204 })) {
  const mock = mockFetch({
    'GET /api/v1/me': json(makeMe()),
    'GET /api/v1/appearance': () => json({ theme }),
    'PUT /api/v1/appearance': () => save(),
  })
  const saved = () => mock.fetch.mock.calls.filter(([, init]) => init?.method === 'PUT').map(([, init]) => JSON.parse(String(init!.body)))
  return { ...mock, saved }
}

describe('appearance', () => {
  afterEach(() => {
    showTheme('')
    localStorage.clear()
  })

  it('opens with the theme chosen on another device', async () => {
    serve('gruvbox')
    renderApp('/me')
    await waitFor(() => expect(painted()).toBe('#fbf1c7'))
    expect(await screen.findByRole('radio', { name: 'Gruvbox' })).toBeChecked()
  })

  it('paints with the one chosen, saves it for the person, and goes back to that of Ahoy', async () => {
    const { saved } = serve('')
    renderApp('/me')
    expect(await screen.findByRole('radio', { name: 'Ahoy' })).toBeChecked()
    await userEvent.click(screen.getByRole('radio', { name: 'Gruvbox' }))
    await waitFor(() => expect(painted()).toBe('#fbf1c7'))
    await waitFor(() => expect(saved()).toEqual([{ theme: 'gruvbox' }]))
    await userEvent.click(screen.getByRole('radio', { name: 'Ahoy' }))
    await waitFor(() => expect(painted()).toBe(''))
    await waitFor(() => expect(saved()).toEqual([{ theme: 'gruvbox' }, { theme: '' }]))
  })

  it('goes back and says so when it could not be saved', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    serve('nord', () => json({ error: { code: 'INTERNAL', message: 'Not now' } }, 500))
    renderApp('/me')
    await waitFor(() => expect(screen.getByRole('radio', { name: 'Nord' })).toBeChecked())
    await userEvent.click(screen.getByRole('radio', { name: 'Gruvbox' }))
    expect(await screen.findByText('Not now')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('radio', { name: 'Nord' })).toBeChecked())
    expect(painted()).toBe('#f7f9fb')
  })
})
