import type { ReactNode } from 'react'

import { COLORS, type Look, type Mood } from '@/lib/mascots'
import { cn } from '@/lib/utils'

const INK = '#23242b'
const line = { fill: 'none', stroke: INK, strokeWidth: 3, strokeLinecap: 'round' } as const

interface Paint {
  body: string
  dark: string
  light: string
}
interface Character {
  /** Where its face goes, and how large. */
  face: [x: number, y: number, scale: number]
  hat: [x: number, y: number, scale: number]
  /** Where the arm that it raises begins. */
  arm: [x: number, y: number]
  beak?: boolean
  draw: (c: Paint) => ReactNode
}

// Each in a square of 100.
const CHARACTER: Record<Look['character'], Character> = {
  octopus: {
    face: [50, 46, 1],
    hat: [50, 20, 1],
    arm: [80, 60],
    draw: ({ body, dark, light }) => (
      <>
        <path fill={dark} d="M27 58C20 66 13 68 12 78c0 7 9 8 11 1 1-5 6-6 10-8Z M73 58c7 8 14 10 15 20 0 7-9 8-11 1-1-5-6-6-10-8Z" />
        <path
          fill={body}
          d="M31 62c-3 9-7 13-5 21 2 7 11 5 10-2-1-5 3-9 5-13Z M69 62c3 9 7 13 5 21-2 7-11 5-10-2 1-5-3-9-5-13Z M43 66c-1 8-3 13-1 19 3 6 13 6 16 0 2-6 0-11-1-19Z"
        />
        <path fill={body} d="M50 17c-19 0-30 13-30 28 0 14 11 26 30 26s30-12 30-26c0-15-11-28-30-28Z" />
        <circle cx="33" cy="27" r="3.6" fill={light} opacity=".7" />
        <circle cx="41" cy="22.5" r="2.2" fill={light} opacity=".7" />
      </>
    ),
  },
  crab: {
    face: [50, 56, 1],
    hat: [50, 35, 1],
    arm: [80, 54],
    draw: ({ body, dark, light }) => (
      <>
        <path stroke={dark} strokeWidth="6" strokeLinecap="round" d="M26 74l-9 9M36 79l-5 9M74 74l9 9M64 79l5 9" />
        <path fill="none" stroke={dark} strokeWidth="6" strokeLinecap="round" d="M25 56C15 54 12 47 14 40M75 56c10-2 13-9 11-16" />
        <path
          fill={body}
          d="M14 43C3 40 2 26 11 20c0 6 3 8 5 9 1-3 4-6 9-6 4 10-1 19-11 20Z M86 43c11-3 12-17 3-23 0 6-3 8-5 9-1-3-4-6-9-6-4 10 1 19 11 20Z"
        />
        <ellipse cx="50" cy="59" rx="32" ry="24" fill={body} />
        <path fill={light} opacity=".75" d="M27 70c7 9 39 9 46 0-6 17-40 17-46 0Z" />
      </>
    ),
  },
  whale: {
    face: [44, 56, 1],
    hat: [42, 33, 1],
    arm: [66, 66],
    draw: ({ body, dark, light }) => (
      <>
        <path fill={dark} d="M76 58c9-1 11-9 10-16-7 0-11-4-12-10 7-2 12 1 14 5 3-4 7-5 11-3 0 8-4 12-9 13 1 12-4 22-14 24Z" />
        <path fill={body} d="M12 58c0-16 13-27 32-27 18 0 26 11 34 17 3 2 7 0 9-1 1 19-12 36-42 36-22 0-33-10-33-25Z" />
        <path fill={light} d="M14 67c14 7 40 8 58 2-6 9-15 14-28 14-16 0-26-6-30-16Z" />
        <path stroke={dark} strokeWidth="1.8" strokeLinecap="round" opacity=".35" d="M26 73v6M36 75v7M46 75v7M56 74v5" />
      </>
    ),
  },
  jellyfish: {
    face: [50, 44, 1],
    hat: [50, 18, 1],
    arm: [78, 52],
    draw: ({ body, dark, light }) => (
      <>
        <path
          fill="none"
          stroke={dark}
          strokeWidth="5.5"
          strokeLinecap="round"
          d="M30 60c-5 8 4 11 0 19s2 9 1 12M43 62c-4 8 4 12 0 20s2 8 1 12M57 62c4 8-4 12 0 20s-2 8-1 12M70 60c5 8-4 11 0 19s-2 9-1 12"
        />
        <path
          fill={body}
          d="M18 54c0-22 13-38 32-38s32 16 32 38c0 5-3 9-7 9-5 0-5-4-9-4s-4 5-8 5-4-4-8-4-4 4-8 4-4-5-8-5-4 4-9 4c-4 0-7-4-7-9Z"
        />
        <path fill="none" stroke={light} strokeWidth="4.5" strokeLinecap="round" opacity=".8" d="M27 38c2-8 7-13 13-15" />
      </>
    ),
  },
  pufferfish: {
    face: [49, 51, 1.05],
    hat: [49, 23, 1],
    arm: [80, 58],
    draw: ({ body, dark, light }) => (
      <>
        <path
          fill={dark}
          d="M49 13l5 11H44ZM22 22l11 6-7 7ZM76 22l-4 13-7-7ZM11 48l11-4v10ZM22 82l4-13 7 7ZM76 82l-11-6 7-7ZM49 92l-5-10h10Z M78 53c7-9 13-10 18-8-3 5-3 11 0 16-5 2-11 1-18-8Z"
        />
        <circle cx="49" cy="53" r="31" fill={body} />
        <path fill={light} d="M20 63c14 9 44 9 58 0-4 13-15 21-29 21S24 76 20 63Z" />
      </>
    ),
  },
  seagull: {
    face: [42, 36, 0.86],
    hat: [42, 15, 0.9],
    arm: [74, 56],
    beak: true,
    draw: ({ body, dark }) => (
      <>
        <path stroke="#e8912d" strokeWidth="4.5" strokeLinecap="round" d="M44 82v9M58 82v9M38 92h10M52 92h10" />
        <path fill="#3b3f4c" d="M74 60l22-7-5 9 6 3-22 10Z" />
        <path
          fill="#f7f8fb"
          // White on white, it would not be seen.
          stroke="#c3c8d4"
          strokeWidth="1.6"
          d="M42 13c-14 0-23 10-23 23 0 9 3 13 3 22 0 16 12 26 29 26 18 0 31-10 33-26-9 2-17-1-20-9 1-4 1-9 1-13 0-13-9-23-23-23Z"
        />
        <path fill={body} d="M44 58c12-8 30-8 44-1-5 15-19 21-31 18-8-2-13-9-13-17Z" />
        <path fill={dark} d="M62 74c10 0 20-6 26-17l5 2c-5 12-18 19-31 15Z" />
      </>
    ),
  },
}

/** Its eyes, looking up or down. */
function Eyes({ kind, look }: { kind: Look['eyes']; look: number }) {
  if (kind === 'one') {
    return (
      <>
        <circle r="11.5" fill="#fff" />
        <circle cx="1" cy={look} r="6.2" fill={INK} />
        <circle cx="3.5" cy={look - 2.5} r="2" fill="#fff" />
      </>
    )
  }
  return [-12, 12].map((x) => (
    <g key={x} transform={`translate(${x} 0)`}>
      {kind === 'round' && (
        <>
          <circle r="7.5" fill="#fff" />
          <circle cx="1" cy={look} r="4.2" fill={INK} />
          <circle cx="2.6" cy={look - 1.8} r="1.4" fill="#fff" />
        </>
      )}
      {kind === 'dots' && (
        <>
          <ellipse cy={look / 2} rx="3.8" ry="4.8" fill={INK} />
          <circle cx="1.2" cy={look / 2 - 1.7} r="1.2" fill="#fff" />
        </>
      )}
      {kind === 'happy' && <path {...line} d="M-5 2q5-8 10 0" />}
    </g>
  ))
}

function Mouth({ mood, beak }: { mood: Mood; beak?: boolean }) {
  if (beak) {
    return (
      <>
        <path fill="#f5a623" d="M-8 9q8-5 16 0q-1 9-8 10q-7-1-8-10Z" />
        <path fill="none" stroke="#c97a12" strokeWidth="1.6" d="M-6 11.5q6 2 12 0" />
      </>
    )
  }
  if (mood === 'asleep') return <ellipse cy="13" rx="2.2" ry="1.8" fill={INK} />
  if (mood === 'waiting') return <ellipse cy="14" rx="3.6" ry="4.2" fill={INK} />
  return <path {...line} d={mood === 'working' ? 'M-3.5 13h7' : 'M-5 11.5q5 5.5 10 0'} />
}

const HAT: Partial<Record<Look['extra'], ReactNode>> = {
  sailor: (
    <>
      <path fill="#fff" d="M-15 1c-4-12 34-12 30 0Z" />
      <rect x="-18" y="-1" width="36" height="7" rx="3.5" fill="#fff" />
      <rect x="-18" y="2.5" width="36" height="3.2" rx="1.6" fill="#2f5fa8" />
    </>
  ),
  captain: (
    <>
      <path fill="#fff" d="M-19-2c-1-14 39-14 38 0Z" />
      <rect x="-16" y="-3" width="32" height="6.5" fill="#22304f" />
      <path fill="#111827" d="M-17 3.5h34c-3 6-31 6-34 0Z" />
      <circle cy="-5.5" r="3.4" fill="#f2b632" />
    </>
  ),
  cap: (
    <>
      <path fill="#e4574c" d="M-15 3c-1-17 31-17 30 0Z" />
      <path fill="#b93b32" d="M8 3h16c4 0 4-5-1-5.5H10Z" />
      <circle cy="-10.5" r="2" fill="#b93b32" />
    </>
  ),
  antenna: (
    <>
      <path fill="none" stroke="#8d93a3" strokeWidth="3" strokeLinecap="round" d="M0 3q-3-7 1-13" />
      <circle cx="1.5" cy="-12" r="4.5" fill="#ffd84d" />
    </>
  ),
}

/**
 * The mascot of an agent. Small, it is a square like a picture and keeps still. `lively`, it has nothing behind, moves,
 * and shows what its agent does.
 */
export function Mascot({ look, mood = 'awake', lively, className }: { look: Look; mood?: Mood; lively?: boolean; className?: string }) {
  const paint = COLORS[look.color]
  const { face, hat, arm, beak, draw } = CHARACTER[look.character]
  const asleep = mood === 'asleep'
  const one = look.eyes === 'one'
  const at = ([x, y, scale]: [number, number, number]) => `translate(${x} ${y}) scale(${scale})`
  return (
    <svg
      viewBox="0 0 100 100"
      aria-hidden
      data-mascot={`${look.character} ${look.color} ${look.eyes} ${look.extra}`}
      data-mood={mood}
      // On the whole of it: Safari has no filters for a part.
      className={cn(lively ? 'mascot overflow-visible' : 'rounded-[22%]', asleep && 'brightness-90 saturate-50', className)}
    >
      {!lively && <rect width="100" height="100" fill={paint.light} />}
      {/* In the square, a hat needs its place. */}
      <g transform={lively ? undefined : HAT[look.extra] ? 'translate(3 6) scale(.94)' : 'translate(-3 -2) scale(1.06)'}>
        <g data-part="all">
          {lively && mood === 'waiting' && (
            <g data-part="arm">
              <path fill="none" stroke={paint.dark} strokeWidth="7.5" strokeLinecap="round" d={`M${arm[0]} ${arm[1]}q12-8 9-27`} />
              <circle cx={arm[0] + 9} cy={arm[1] - 29} r="5.5" fill={paint.body} />
            </g>
          )}
          {draw(paint)}
          <g transform={at(face)}>
            {look.extra === 'headphones' && (
              <>
                <path fill="none" stroke="#3a3d49" strokeWidth="4.5" d="M-29 4c-2-42 60-42 58 0" />
                <rect x="-34" y="-3" width="9" height="16" rx="4.5" fill="#f2b632" />
                <rect x="25" y="-3" width="9" height="16" rx="4.5" fill="#f2b632" />
              </>
            )}
            {!beak && !asleep && [-21, 21].map((x) => <ellipse key={x} cx={x} cy="9" rx="3.6" ry="2.4" fill="#ff4f6d" opacity=".3" />)}
            <g data-part="eyes">
              {asleep ? (
                (one ? [0] : [-12, 12]).map((x) => <path key={x} {...line} d={`M${x - 5.5} 0q5.5 5 11 0`} />)
              ) : (
                <Eyes kind={look.eyes} look={mood === 'working' ? 2.6 : mood === 'waiting' ? -1.6 : 0} />
              )}
            </g>
            {look.extra === 'glasses' && (
              <g fill="#ffffff22" stroke={INK} strokeWidth="2.8">
                {one ? <circle r="13.5" /> : [-12, 12].map((x) => <circle key={x} cx={x} r="9.5" />)}
                {!one && <path fill="none" d="M-2.5 0q2.5-2 5 0" />}
              </g>
            )}
            <Mouth mood={mood} beak={beak} />
          </g>
          <g transform={at(hat)}>{HAT[look.extra]}</g>
        </g>
        {lively && mood === 'working' && (
          <>
            <path fill="#c9ced9" d="M31 97l4-21h30l4 21Z" />
            <path fill="#8f96a6" d="M29 95h42v3.5H29Z" />
            <circle cx="50" cy="86" r="3" fill="#8f96a6" />
          </>
        )}
        {lively && asleep && (
          <g fill="none" stroke="#a9adba" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round">
            <path data-part="z" d="M80 22h7l-7 8h7" />
            <path data-part="z" d="M90 8h5l-5 6h5" />
          </g>
        )}
      </g>
    </svg>
  )
}
