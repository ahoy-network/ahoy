import { stripOf } from '@/lib/strip'

it.each([
  [0, 84, 'right'],
  [84, 0, 'left'],
  [0, 0, undefined],
  [62, 62, undefined], // a phone on its side
  [84, 84, undefined],
])('with %i on the left and %i on the right', (left, right, want) => {
  expect(stripOf(left, right)).toBe(want)
})
