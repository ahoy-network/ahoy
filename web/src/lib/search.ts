const fold = (text: string) =>
  text
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()

/** Whether a text has every word of the query, without minding case or accents. */
export function matches(text: string, query: string): boolean {
  const where = fold(text)
  return fold(query)
    .split(/\s+/)
    .every((word) => where.includes(word))
}
