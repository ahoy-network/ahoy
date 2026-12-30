import type { NoticeSource } from '@/lib/api'

/** An app asks every few seconds, so after this it is not running. */
const GONE = 2 * 60_000

/** Whether an app is there to take the answers. */
export const connected = (source: NoticeSource, now: number) => !!source.seen_at && now - Date.parse(source.seen_at) < GONE

/** Whether a connector has a phone to link. */
export const unlinked = (source: NoticeSource) => source.pairing !== undefined && source.pairing.state !== 'done'
