import type { Presence } from '@/lib/agents'
import type { Mascot } from '@/lib/api'

// The parts of a mascot. Their names are stored: one may be added, and never called another way.
export const CHARACTERS = { octopus: 'Octopus', crab: 'Crab', whale: 'Whale', jellyfish: 'Jellyfish', pufferfish: 'Pufferfish', seagull: 'Seagull' }
export const EYES = { round: 'Round', dots: 'Dots', happy: 'Happy', one: 'Only one' }
export const EXTRAS = {
  none: 'Nothing',
  sailor: 'Sailor hat',
  captain: 'Captain hat',
  cap: 'Cap',
  antenna: 'Antenna',
  glasses: 'Glasses',
  headphones: 'Headphones',
}

/** Its body, what is darker and what is lighter, which is also what is behind it. */
export const COLORS = {
  coral: { name: 'Coral', body: '#ff7d66', dark: '#d9523d', light: '#ffd3c8' },
  yellow: { name: 'Yellow', body: '#ffc845', dark: '#dd9a14', light: '#fff0c2' },
  mint: { name: 'Mint', body: '#55d1a5', dark: '#249b73', light: '#cff5e6' },
  blue: { name: 'Blue', body: '#5aa9f5', dark: '#2a74c4', light: '#d3e8ff' },
  lilac: { name: 'Lilac', body: '#a98bf3', dark: '#7655cb', light: '#e5dcff' },
  pink: { name: 'Pink', body: '#f78fc0', dark: '#cf5a93', light: '#ffdcec' },
}

export interface Look extends Mascot {
  character: keyof typeof CHARACTERS
  color: keyof typeof COLORS
  eyes: keyof typeof EYES
  extra: keyof typeof EXTRAS
}

export const namesOf = <T extends object>(parts: T) => Object.keys(parts) as (keyof T)[]

/** A mascot from any number: the same one gives the same mascot. */
function lookOf(n: number): Look {
  const take = <T,>(all: T[]): T => {
    const one = all[n % all.length]!
    n = Math.floor(n / all.length)
    return one
  }
  return { character: take(namesOf(CHARACTERS)), color: take(namesOf(COLORS)), eyes: take(namesOf(EYES)), extra: take(namesOf(EXTRAS)) }
}

/** That of an agent which nobody gave one: always the same, for everyone. */
export function mascotOf(agent: string): Look {
  let h = 0x811c9dc5
  for (const c of agent) h = Math.imul(h ^ c.charCodeAt(0), 0x01000193) >>> 0
  h = Math.imul(h ^ (h >>> 15), 0x2c1b3c6d) >>> 0
  return lookOf((h ^ (h >>> 13)) >>> 0)
}

export const anyMascot = (): Look => lookOf(Math.floor(Math.random() * 2 ** 32))

/** A stored one, where a part that this version does not have is that of the automatic one. */
export function knownMascot(stored: Mascot, agent: string): Look {
  const has = <T extends object>(parts: T, name: string): name is Extract<keyof T, string> => Object.hasOwn(parts, name)
  const other = mascotOf(agent)
  return {
    character: has(CHARACTERS, stored.character) ? stored.character : other.character,
    color: has(COLORS, stored.color) ? stored.color : other.color,
    eyes: has(EYES, stored.eyes) ? stored.eyes : other.eyes,
    extra: has(EXTRAS, stored.extra) ? stored.extra : 'none',
  }
}

export type Mood = 'awake' | 'working' | 'waiting' | 'asleep'

/** What it does. Where nobody says how its agent is, it is awake. */
export const moodOf = (presence?: Presence): Mood =>
  presence === 'working' || presence === 'waiting' ? presence : presence === 'offline' || presence === 'paused' ? 'asleep' : 'awake'
