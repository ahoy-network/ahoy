import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { startKeyboard } from '@/lib/keyboard'

const root = document.documentElement
let seen: EventTarget & { height: number; scale: number; offsetTop: number }

function leaves(height: number, scale = 1) {
  Object.assign(seen, { height, scale })
  seen.dispatchEvent(new Event('resize'))
}

beforeEach(() => {
  document.body.innerHTML = '<div data-shell><input /></div>'
  seen = Object.assign(new EventTarget(), { height: 800, scale: 1, offsetTop: 46 })
  vi.stubGlobal('visualViewport', seen)
  vi.stubGlobal('scrollTo', vi.fn())
  vi.spyOn(root, 'clientHeight', 'get').mockReturnValue(800)
  startKeyboard()
})

afterEach(() => {
  leaves(800)
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

test('the app takes what the keyboard leaves, with the field in view, and all of it again when it closes', () => {
  const field = document.querySelector('input')!
  field.scrollIntoView = vi.fn()
  field.focus()

  leaves(460)
  expect(root.style.getPropertyValue('--seen')).toBe('460px')
  expect(root.style.getPropertyValue('--seen-from')).toBe('46px')
  expect(root).toHaveAttribute('data-keyboard')
  expect(field.scrollIntoView).toHaveBeenCalledOnce()
  expect(window.scrollTo).toHaveBeenCalledWith(0, 0)

  leaves(800)
  expect(root.style.getPropertyValue('--seen')).toBe('')
  expect(root).not.toHaveAttribute('data-keyboard')
})

test('says when the keyboard leaves little to see', () => {
  const field = document.querySelector('input')!
  field.scrollIntoView = vi.fn()
  field.focus()

  leaves(460)
  expect(root).not.toHaveAttribute('data-tight')
  leaves(205)
  expect(root).toHaveAttribute('data-tight')
  leaves(800)
  expect(root).not.toHaveAttribute('data-tight')
})

test('a bar of the browser and a zoom are not a keyboard', () => {
  leaves(740)
  expect(root).not.toHaveAttribute('data-keyboard')

  leaves(400, 2)
  expect(root).not.toHaveAttribute('data-keyboard')
  expect(window.scrollTo).not.toHaveBeenCalled()
})

test('a page outside of the app is left alone', () => {
  document.body.innerHTML = '<input />'
  leaves(460)
  expect(root).not.toHaveAttribute('data-keyboard')
  expect(window.scrollTo).not.toHaveBeenCalled()
})
