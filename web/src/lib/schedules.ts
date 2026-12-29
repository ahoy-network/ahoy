const short = new Intl.DateTimeFormat(undefined, { weekday: 'short', timeZone: 'UTC' })
const long = new Intl.DateTimeFormat(undefined, { weekday: 'long', timeZone: 'UTC' })

/** The days from Monday, numbered as the server does: 0 is Sunday. */
export const WEEK = [1, 2, 3, 4, 5, 6, 0].map((value) => {
  const at = new Date(Date.UTC(2023, 0, 1 + value)) // that day was a Sunday
  return { value, short: short.format(at), name: long.format(at) }
})

/** Some days of the week in a few words. */
export function daysText(days: number[]): string {
  if (days.length === 7) return 'Every day'
  if ([1, 2, 3, 4, 5].every((d) => days.includes(d)) && days.length === 5) return 'Monday to Friday'
  return WEEK.filter((d) => days.includes(d.value))
    .map((d) => d.short)
    .join(', ')
}

/** Today, where the person is, as a date input writes it. */
export function today(): string {
  const now = new Date()
  return [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, '0')).join('-')
}
