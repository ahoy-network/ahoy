import { describe, expect, it } from 'vitest'

import { AHOY, coloursOf, contrast, themeOf, THEMES } from '@/lib/themes'

const each = THEMES.flatMap((t) => (['light', 'dark'] as const).map((mode) => [`${t.name} ${mode}`, t[mode], mode === 'dark'] as const))

describe('themes', () => {
  it.each(each)('%s can be read', (_, palette, dark) => {
    const c = coloursOf(palette, dark)
    const grounds = [c['--bg-main'], c['--bg-app'], c['--bg-raised'], c['--bg-sunk']]
    for (const ground of grounds) {
      for (const name of ['--fg', '--fg-muted', '--fg-faint', '--link', '--danger', '--attention', '--online-text', '--code-word', '--code-text', '--code-value', '--code-name'] as const) {
        expect(contrast(c[name], ground), `${name} over ${ground}`).toBeGreaterThanOrEqual(4.5)
      }
      for (const name of ['--ink', '--unread', '--online', '--attention-dot', '--info'] as const) {
        expect(contrast(c[name], ground), `${name} over ${ground}`).toBeGreaterThanOrEqual(3)
      }
    }
    expect(contrast(c['--ink-fg'], c['--ink'])).toBeGreaterThanOrEqual(4.5)
    expect(contrast(c['--attention'], c['--attention-soft'])).toBeGreaterThanOrEqual(4.5)
    expect(contrast(c['--link'], c['--link-soft'])).toBeGreaterThanOrEqual(4.5)
  })

  it.each(each)('%s has every colour written as one', (_, palette, dark) => {
    for (const colour of Object.values(palette)) expect(colour).toMatch(/^#[0-9a-f]{6}$/)
    for (const colour of Object.values(coloursOf(palette, dark))) expect(colour).toMatch(/^(#[0-9a-f]{6}|color-mix\(in oklab, #[0-9a-f]{6} \d+%, transparent\))$/)
  })

  it('leaves alone what can already be read', () => {
    const dark = coloursOf(themeOf('gruvbox').dark, true)
    expect(dark['--bg-main']).toBe('#282828')
    expect(dark['--fg']).toBe('#f2f0eb')
    expect(dark['--ink']).toBe('#fe8019')
  })

  it('has names of its own, which the server takes', () => {
    expect(new Set(THEMES.map((t) => t.id)).size).toBe(THEMES.length)
    for (const t of THEMES) if (t !== AHOY) expect(t.id).toMatch(/^[a-z0-9]+(-[a-z0-9]+)*$/)
    expect(themeOf('one-from-tomorrow')).toBe(AHOY)
  })
})
