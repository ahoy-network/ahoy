import { way } from '@/lib/motion'

const at = (address: string) => {
  const { pathname, search } = new URL(address, 'http://ahoy.test')
  return { pathname, search }
}

it.each([
  ['/chats', '/rooms/r-1', 'in'],
  ['/rooms/r-1', '/chats', 'out'],
  ['/rooms/r-1', '/rooms/r-1?thread=m-1', 'in'],
  ['/rooms/r-1?details', '/rooms/r-1', 'out'],
  ['/chats', '/activity', undefined],
  ['/me', '/connections', undefined],
  ['/rooms/r-1', '/rooms/r-1/settings', undefined],
  ['/', '/chats', undefined],
])('from %s to %s', (from, to, want) => {
  expect(way(at(from), at(to))).toBe(want)
})
