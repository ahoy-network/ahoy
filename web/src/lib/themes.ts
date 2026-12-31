// Themes. One is a few colours, and the rest of what Ahoy paints comes from
// them, always with enough contrast to be read. It is data and never code, so
// one made by someone else can do nothing but colour.

/** The colours of a theme, each as #rrggbb. */
export interface Palette {
  background: string
  text: string
  /** The main action, what is open and what is unread. */
  accent: string
  link: string
  green: string
  yellow: string
  red: string
  /** What is around the page. It comes from the background when nobody says it. */
  sidebar?: string
}

export interface Theme {
  /** What is stored. It never changes. */
  id: string
  name: string
  light: Palette
  dark: Palette
}

/** The one of Ahoy. Its colours are in index.css, and these only show how it looks. */
export const AHOY: Theme = {
  id: '',
  name: 'Ahoy',
  light: { background: '#ffffff', sidebar: '#f6f7f8', text: '#1a1c1f', accent: '#1f2124', link: '#2a5db0', green: '#2c9d62', yellow: '#c98a2b', red: '#c0392b' },
  dark: { background: '#151618', sidebar: '#0e0f10', text: '#e7e8ea', accent: '#e7e8ea', link: '#86b0f0', green: '#4fb880', yellow: '#dba850', red: '#e8776a' },
}

export const THEMES: Theme[] = [
  AHOY,
  {
    id: 'gruvbox',
    name: 'Gruvbox',
    light: { background: '#fbf1c7', sidebar: '#f2e5bc', text: '#3c3836', accent: '#af3a03', link: '#076678', green: '#79740e', yellow: '#b57614', red: '#9d0006' },
    // Its own letters (#ebdbb2) are too yellow for a whole chat.
    dark: { background: '#282828', sidebar: '#1d2021', text: '#f2f0eb', accent: '#fe8019', link: '#83a598', green: '#b8bb26', yellow: '#fabd2f', red: '#fb4934' },
  },
  {
    id: 'nord',
    name: 'Nord',
    light: { background: '#f7f9fb', sidebar: '#e5e9f0', text: '#2e3440', accent: '#5e81ac', link: '#5e81ac', green: '#a3be8c', yellow: '#ebcb8b', red: '#bf616a' },
    dark: { background: '#2e3440', text: '#e5e9f0', accent: '#88c0d0', link: '#81a1c1', green: '#a3be8c', yellow: '#ebcb8b', red: '#bf616a' },
  },
  {
    id: 'dracula',
    name: 'Dracula',
    light: { background: '#fffbeb', text: '#1f1f1f', accent: '#644ac9', link: '#036a96', green: '#14710a', yellow: '#846e15', red: '#cb3a2a' },
    dark: { background: '#282a36', sidebar: '#21222c', text: '#f8f8f2', accent: '#bd93f9', link: '#8be9fd', green: '#50fa7b', yellow: '#f1fa8c', red: '#ff5555' },
  },
  {
    id: 'solarized',
    name: 'Solarized',
    light: { background: '#fdf6e3', sidebar: '#eee8d5', text: '#073642', accent: '#268bd2', link: '#268bd2', green: '#859900', yellow: '#b58900', red: '#dc322f' },
    dark: { background: '#073642', sidebar: '#002b36', text: '#d5dcd8', accent: '#2aa198', link: '#268bd2', green: '#859900', yellow: '#b58900', red: '#dc322f' },
  },
]

/** The theme with that name, or the one of Ahoy. */
export const themeOf = (id: string): Theme => THEMES.find((t) => t.id === id) ?? AHOY

type Three = [number, number, number]

const channels = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255) as Three
const linear = (c: number) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
const gamma = (c: number) => (c <= 0.0031308 ? c * 12.92 : 1.055 * c ** (1 / 2.4) - 0.055)

/** Lightness and two axes of colour, where equal steps look equal (Oklab). */
function toLab(hex: string): Three {
  const [r, g, b] = channels(hex).map(linear) as Three
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
  return [
    0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
    0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
  ]
}

function toHex([L, a, b]: Three): string {
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3
  return `#${[
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ]
    .map((c) => Math.round(255 * gamma(Math.min(1, Math.max(0, c)))).toString(16).padStart(2, '0'))
    .join('')}`
}

/** One colour with a part of another, from 0 to 1. */
function mix(one: string, other: string, part: number): string {
  const [a, b] = [toLab(one), toLab(other)]
  return toHex(a.map((v, i) => v + (b[i]! - v) * part) as Three)
}

function luminance(hex: string): number {
  const [r, g, b] = channels(hex).map(linear) as Three
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

/** How well one is told from the other, from 1 to 21 (WCAG). */
export function contrast(one: string, other: string): number {
  const [a, b] = [luminance(one), luminance(other)]
  return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)
}

/** The nearest one that is told from every ground: the same colour, lighter or darker. */
function told(colour: string, grounds: string[], least: number, dark: boolean): string {
  const lab = toLab(colour)
  let now = colour
  while (grounds.some((g) => contrast(now, g) < least)) {
    lab[0] += dark ? 0.01 : -0.01
    if (lab[0] < 0 || lab[0] > 1) return dark ? '#ffffff' : '#000000'
    now = toHex(lab)
  }
  return now
}

const READ = 4.5
const SEEN = 3

/** What index.css calls each colour of Ahoy, with those of a theme. */
export function coloursOf(p: Palette, dark: boolean) {
  const { background, text, accent } = p
  const sidebar = p.sidebar ?? mix(background, dark ? '#000000' : text, dark ? 0.16 : 0.05)
  const raised = dark ? mix(background, text, 0.05) : mix(background, '#ffffff', 0.45)
  const sunk = mix(background, text, dark ? 0.08 : 0.05)
  const linkSoft = mix(background, p.link, 0.16)
  const attentionSoft = mix(background, p.yellow, 0.14)
  const selected = dark ? 16 : 14
  // Letters go over all of these.
  const grounds = [background, sidebar, raised, sunk, ...[background, sidebar, raised].map((g) => mix(g, accent, selected / 100))]
  const read = (colour: string, ...more: string[]) => told(colour, [...grounds, ...more], READ, dark)
  const seen = (colour: string) => told(colour, grounds, SEEN, dark)
  const ink = seen(accent)
  const letters = [background, text, '#ffffff', '#000000']
  const link = read(p.link, linkSoft)
  const green = read(p.green)
  const yellow = read(p.yellow, attentionSoft)
  return {
    '--bg-app': sidebar,
    '--bg-main': background,
    '--bg-raised': raised,
    '--bg-sunk': sunk,
    '--fg': read(text),
    '--fg-muted': read(mix(text, background, 0.2)),
    '--fg-faint': read(mix(text, background, 0.38)),
    '--line': mix(background, text, 0.12),
    '--line-strong': mix(background, text, 0.24),
    '--hover': `color-mix(in oklab, ${text} 6%, transparent)`,
    '--selected': `color-mix(in oklab, ${accent} ${selected}%, transparent)`,
    '--field': `color-mix(in oklab, ${text} 10%, transparent)`,
    '--ink': ink,
    '--ink-fg': letters.find((c) => contrast(c, ink) >= READ)!,
    '--unread': ink,
    '--link': link,
    '--link-soft': linkSoft,
    '--info': seen(p.link),
    '--attention': yellow,
    '--attention-soft': attentionSoft,
    '--attention-dot': seen(p.yellow),
    '--online': seen(p.green),
    '--online-text': green,
    '--paused': mix(text, background, 0.5),
    '--danger': read(p.red),
    '--code-word': read(accent),
    '--code-text': green,
    '--code-value': yellow,
    '--code-name': link,
  }
}
