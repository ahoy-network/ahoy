import { EditorView } from '@codemirror/view'
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'

import { TextBox } from '@/components/TextBox'
import { writtenIn } from '@/test/utils'

const box = () => screen.getByRole('textbox', { name: 'Text' })
const view = () => EditorView.findFromDOM(box())!
const select = (anchor: number, head = anchor) => act(() => view().dispatch({ selection: { anchor, head } }))

function Page({ start = '', readOnly }: { start?: string; readOnly?: boolean }) {
  const [text, setText] = useState(start)
  return (
    <>
      <TextBox aria-label="Text" value={text} onWrite={setText} readOnly={readOnly} />
      <output>{text}</output>
      <button onClick={() => setText('')}>Send</button>
    </>
  )
}

/** What a browser gives with a paste. */
function paste(text: string) {
  const clipboardData = { getData: (type: string) => (type === 'text/plain' ? text : ''), types: ['text/plain'] }
  fireEvent.paste(box(), { clipboardData })
}

describe('TextBox', () => {
  it('shows the format of what one writes, and keeps its marks', async () => {
    render(<Page />)
    await userEvent.type(box(), 'a **b** `c`')
    expect(within(box()).getByText('b')).toHaveClass('font-semibold')
    expect(within(box()).getByText('c')).toHaveClass('font-mono')
    expect(within(box()).getAllByText('**')[0]).toHaveClass('text-faint')
    expect(screen.getByRole('status')).toHaveTextContent('a **b** `c`')
  })

  it('undoes a format by itself, and what was typed before it apart', async () => {
    render(<Page />)
    await userEvent.type(box(), 'one')
    select(0, 3)
    await userEvent.keyboard('{Control>}b{/Control}')
    expect(writtenIn(box())).toBe('**one**')
    await userEvent.keyboard('{Control>}z{/Control}')
    expect(writtenIn(box())).toBe('one')
    await userEvent.keyboard('{Control>}z{/Control}')
    expect(writtenIn(box())).toBe('')
  })

  it('does not bring back what was sent', async () => {
    render(<Page />)
    await userEvent.type(box(), 'sent')
    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    expect(writtenIn(box())).toBe('')
    await userEvent.type(box(), '{Control>}z{/Control}')
    expect(writtenIn(box())).toBe('')
  })

  it('makes a link of an address pasted over a text, and pastes the rest as it is', () => {
    render(<Page start="see docs" />)
    select(4, 8)
    paste('https://a.test/x')
    expect(writtenIn(box())).toBe('see [docs](https://a.test/x)')
    paste('\n<b>x</b>')
    expect(writtenIn(box())).toBe('see [docs](https://a.test/x)\n<b>x</b>')
  })

  it('changes nothing when it is only to read', async () => {
    render(<Page start="one" readOnly />)
    select(0, 3)
    await userEvent.type(box(), 'x{Enter}{Control>}b{/Control}')
    paste('https://a.test')
    expect(writtenIn(box())).toBe('one')
  })

  it('tells the page of each key at once, before the next one', () => {
    render(<Page />)
    act(() => {
      view().dispatch({ changes: { from: 0, insert: 'one' } })
      expect(screen.getByRole('status')).toHaveTextContent('one')
    })
  })

  it('does not let a file dropped on it open in place of the page', () => {
    render(<Page />)
    const dataTransfer = { types: ['Files'], files: [new File(['x'], 'x.txt')] }
    expect(fireEvent.dragOver(box(), { dataTransfer })).toBe(false)
    expect(fireEvent.drop(box(), { dataTransfer })).toBe(false)
    expect(writtenIn(box())).toBe('')
  })

  it('takes a text with the line ends of Windows', () => {
    render(<Page start={'a\r\nb'} />)
    expect(writtenIn(box())).toBe('a\nb')
  })
})
