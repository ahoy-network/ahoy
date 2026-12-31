import { EditorView } from '@codemirror/view'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'

import { TextBox } from '@/components/TextBox'
import { editor } from '@/lib/parts'

// Only here the editor has not come yet.
const part = vi.hoisted(() => ({ come: () => {} }))
vi.mock('@/lib/parts', async () => {
  const { later } = await import('@/lib/later')
  const { Editor } = await import('@/components/Editor')
  const editor = later(() => new Promise((done) => (part.come = () => done(Editor))))
  return { editor: { ...editor, ask: vi.fn(editor.ask) } }
})

const box = () => screen.getByRole('textbox', { name: 'Text' })

function Page({ onSend }: { onSend: (text: string) => void }) {
  const [text, setText] = useState('')
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        onSend(text)
        setText('')
      }}
    >
      <TextBox aria-label="Text" value={text} onWrite={setText} />
    </form>
  )
}

it('lets one write and send before its editor is here, which goes on at the same place', async () => {
  const onSend = vi.fn()
  render(<Page onSend={onSend} />)
  await userEvent.type(box(), 'first{Enter}')
  expect(onSend).toHaveBeenCalledWith('first')
  await userEvent.type(box(), 'second')
  await userEvent.keyboard('{ArrowLeft}{ArrowLeft}')
  expect(EditorView.findFromDOM(box())).toBeNull()

  await act(async () => {
    part.come()
    await editor.ask()
  })
  const view = EditorView.findFromDOM(box())!
  expect(view.state.doc.toString()).toBe('second')
  expect(view.state.selection.main.head).toBe(4)
  expect(view.hasFocus).toBe(true)
})
