/** Identity hues, away from danger (25), presence (150) and the accent (258). */
const HUES = [340, 50, 85, 125, 180, 215, 290, 315]

/** The hue of a person, and of their agents: the colour groups, the name identifies. */
export function hueOf(userId: string): number {
  let h = 0
  for (const c of userId) h = (h * 31 + c.charCodeAt(0)) >>> 0
  return HUES[h % HUES.length]!
}

export const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => [...w][0]?.toUpperCase())
    .join('') || '?'
