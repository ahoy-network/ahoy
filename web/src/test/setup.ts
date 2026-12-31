import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, beforeAll, beforeEach, vi } from 'vitest'

import { editor, rest } from '@/lib/parts'
import { FakeEventSource } from '@/test/eventSource'

// jsdom has these elements but not how they open.
HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
  this.open = true
}
HTMLElement.prototype.showPopover ??= function (this: HTMLElement) {
  this.style.display = 'flex'
}
// The text box measures its text, and jsdom has no sizes.
Range.prototype.getClientRects ??= () => [] as unknown as DOMRectList
Range.prototype.getBoundingClientRect ??= () => new DOMRect()

// The parts that come later are here, as they are for anyone after a moment.
beforeAll(async () => {
  if (!vi.isMockFunction(editor.ask)) await Promise.all([editor.ask(), rest.ask()])
})

beforeEach(() => {
  FakeEventSource.opened = []
  vi.stubGlobal('EventSource', FakeEventSource)
})

afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})
