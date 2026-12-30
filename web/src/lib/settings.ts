import type { DeclaredSetting } from '@/lib/api'

/** The settings to show, with what was written and not saved in `drafts`. The server decides the same in `setting.Hidden`. */
export function shownSettings<T extends DeclaredSetting>(settings: T[], drafts: Record<string, string | null>): T[] {
  const has = new Map<string, string>()
  return settings.filter((s) => {
    if (s.when && has.get(s.when.id) !== s.when.is) return false
    const draft = drafts[s.id]
    has.set(s.id, (draft === undefined ? s.value : (draft ?? s.default)) || (s.type === 'boolean' ? 'false' : ''))
    return true
  })
}
