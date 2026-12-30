import type { NoticeSource } from '@/lib/api'

/** Whether a connector has a phone to link. */
export const unlinked = (source: NoticeSource) => source.pairing !== undefined && source.pairing.state !== 'done'
