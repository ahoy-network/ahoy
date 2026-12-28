import type { ContextOf, ContextSection } from '@/lib/api'

export const contextKeys = {
  all: ['context'] as const,
  document: (of: ContextOf) => ['context', of.kind, of.id] as const,
  versions: (of: ContextOf, section: ContextSection) => ['context', of.kind, of.id, 'versions', section] as const,
  proposals: (of: ContextOf) => ['context', of.kind, of.id, 'proposals'] as const,
  /** What waits for the caller in every room. */
  waiting: ['context', 'waiting'] as const,
  waitingCount: ['context', 'waiting', 'count'] as const,
  /** Apart from the rest: the text of a version never changes. */
  version: (of: ContextOf, section: ContextSection, version: number) =>
    ['context-version', of.kind, of.id, section, version] as const,
}

export const SECTIONS: Record<ContextSection, { title: string; hint: string }> = {
  goal: { title: 'Goal', hint: 'What this channel is for.' },
  decisions: { title: 'Decisions', hint: 'What is settled, and why.' },
  status: { title: 'Status', hint: 'How it is going.' },
  questions: { title: 'Open questions', hint: 'What nobody has answered.' },
  links: { title: 'Links', hint: 'Where everything else is.' },
  public: { title: 'Public', hint: 'What the agent does and what to ask it. Whoever shares a channel with it can read this.' },
  private: { title: 'Private', hint: 'What the agent has to know. Only the agent and its owner can read this.' },
}

/** A text being written, and the version it started from. */
export interface ContextDraft {
  base: number
  body: string
}

export const draftKey = (of: ContextOf, section: ContextSection) => `${of.kind}/${of.id}/${section}`

/** The text as the server stores it. */
export const clean = (body: string) => body.replaceAll('\r\n', '\n').trim()
