import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import { Markdown } from '@/components/Markdown'
import type { Mention } from '@/lib/api'

const ann = { handle: 'ann', user_id: 'u-1' } as Mention
const laptop = { handle: 'bob/laptop', user_id: 'u-2', workspace_id: 'w-2' } as Mention
const show = (text: string, mentions?: Mention[]) =>
  render(<Markdown text={text} mentions={mentions} me="u-1" />).container.firstElementChild as HTMLElement

describe('Markdown', () => {
  it('shows the formats', () => {
    const box = show(
      '# Plan\n**bold** _soft_ ~~old~~ `x`\n\n- one\n- [x] two\n\n3. three\n\n> said\n\n| a | b |\n|---|--:|\n| 1 | 2 |',
    )
    expect(within(box).getByRole('heading', { name: 'Plan' })).toBeInTheDocument()
    expect(within(box).getByText('bold').tagName).toBe('STRONG')
    expect(within(box).getByText('soft').tagName).toBe('EM')
    expect(within(box).getByText('old').tagName).toBe('DEL')
    expect(within(box).getByText('x').tagName).toBe('CODE')
    expect(within(box).getByRole('checkbox', { name: 'Done' })).toBeChecked()
    expect(box.querySelector('ol')).toHaveAttribute('start', '3')
    expect(box.querySelector('blockquote')).toHaveTextContent('said')
    expect(within(box).getByRole('cell', { name: '2' })).toHaveStyle({ textAlign: 'right' })
  })

  it.each([
    'one\ntwo',
    'one\n  two\n    three',
    '  first\nsecond',
    'a & b &amp; <b>c</b>',
    '~5 to ~10',
    '2 * 3 * 4, snake_case_name',
    '#',
    '[x] [^1]',
  ])('leaves as it was written: %j', (text) => expect(show(text).textContent).toBe(text))

  it('does not make a title of a line over dashes', () => {
    const box = show('Regards\n---\nBob')
    expect(within(box).queryByRole('heading')).not.toBeInTheDocument()
    expect(box.querySelector('hr')).not.toBeNull()
  })

  it('keeps an answer out of the quote and of the list above it', () => {
    const box = show('> yours\nmine\n- item\nafter')
    expect(box.querySelector('blockquote')!.textContent).toBe('yours')
    expect(box.querySelector('li')!.textContent).toBe('item')
  })

  it('ends a list also after a blank line in it, and not in its code', () => {
    const box = show('- a\n\n  b\nc')
    expect(box.querySelector('li')!.textContent).toBe('ab')
    const code = show('- ```\n  x\n  ```\nmine\n> yours\nafter')
    expect(code.querySelector('pre')!.textContent).toBe('x')
    expect(code.querySelector('li')).not.toHaveTextContent('mine')
    expect(code.querySelector('blockquote')!.textContent).toBe('yours')
  })

  it('runs nothing and loads nothing', () => {
    const box = show(
      '<img src=x onerror=alert(1)>\n\n![pic](https://evil.test/a.png) [run](javascript:alert(1)) [data](data:text/html,x)',
    )
    expect(box.querySelector('img, script, iframe')).toBeNull()
    expect(box).toHaveTextContent('<img src=x onerror=alert(1)>')
    expect(
      within(box)
        .getAllByRole('link')
        .map((a) => a.getAttribute('href')),
    ).toEqual(['https://evil.test/a.png'])
    expect(box).toHaveTextContent('run (javascript:alert(1))')
  })

  it('says where a link goes when it says another place', () => {
    const box = show(
      '[https://bank.test](https://evil.test/login) and [the docs](https://docs.test/a) and [www.a.test](https://a.test)',
    )
    expect(box.textContent).toBe('https://bank.test (evil.test) and the docs and www.a.test')
    expect(within(box).getByRole('link', { name: 'the docs' })).toHaveAttribute('title', 'https://docs.test/a')
    expect(within(box).getByRole('link', { name: 'the docs' })).toHaveAttribute('rel', 'noreferrer')
  })

  it('has no link inside of another', () => {
    const box = show('[![pic](https://a.test/p.png)](https://b.test)')
    expect(box.querySelector('a a')).toBeNull()
    expect(within(box).getByRole('link', { name: 'pic' })).toHaveAttribute('href', 'https://b.test')
  })

  it('marks who it calls, also inside of a format', () => {
    show('**@ann** and @bob/laptop, not @carl', [ann, laptop])
    expect(screen.getByText('@ann')).toHaveClass('font-medium')
    expect(screen.getByText('@bob/laptop')).toHaveClass('text-link')
    expect(screen.queryByText('@carl')).not.toBeInTheDocument()
  })

  it('colours the code and copies it as it is', async () => {
    const user = userEvent.setup()
    const box = show('```ts\nconst a = "<b>"\n```')
    expect(await screen.findByText('const')).toHaveClass('hljs-keyword')
    expect(box.querySelector('pre')).toHaveTextContent('const a = "<b>"')
    await user.click(screen.getByRole('button', { name: 'Copy code' }))
    expect(await screen.findByText('Code copied')).toBeInTheDocument()
    expect(await navigator.clipboard.readText()).toBe('const a = "<b>"')
  })

  it('shows code in a language it does not know', () => {
    expect(show('```nothing\na  b\n```').querySelector('code')!.textContent).toBe('a  b')
  })
})
